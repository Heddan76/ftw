package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/lorenzodonini/ocpp-go/ocpp1.6/smartcharging"

	"github.com/srcfl/ftw/go/internal/config"
	"github.com/srcfl/ftw/go/internal/ocpp"
)

func getOCPPChargers(t *testing.T, srv *Server) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/ocpp/chargers", nil)
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	return out
}

// OCPP off is a normal state the panel renders from, not an error.
func TestOCPPChargersDisabled(t *testing.T) {
	srv := New(&Deps{})
	out := getOCPPChargers(t, srv)
	if out["enabled"] != false {
		t.Fatalf("enabled = %v, want false", out["enabled"])
	}
	if chargers, ok := out["chargers"].([]any); !ok || len(chargers) != 0 {
		t.Fatalf("chargers = %v, want empty array", out["chargers"])
	}
}

func TestOCPPChargersReportsSnapshotSorted(t *testing.T) {
	cfg := &config.Config{OCPP: &config.OCPP{Enabled: true, PortV201: 8888}}
	steerable := true
	srv := New(&Deps{
		Cfg:   cfg,
		CfgMu: &sync.RWMutex{},
		OCPPChargers: func() map[string]ocpp.ChargerView {
			return map[string]ocpp.ChargerView{
				"garage-right": {Online: true, Version: "2.0.1", Pending: true},
				"garage-left": {
					Online: true, Connected: true, Charging: true,
					PowerW: 7400, Version: "1.6", LastAmps: 10,
					Vendor: "Charge Amps", Model: "Dawn",
					FeatureProfiles: "Core,SmartCharging", Steerable: &steerable,
				},
			}
		},
	})
	out := getOCPPChargers(t, srv)
	if out["enabled"] != true {
		t.Fatalf("enabled = %v, want true", out["enabled"])
	}
	// Unset port must surface as the default the listener actually took.
	if out["port"] != float64(8887) {
		t.Fatalf("port = %v, want 8887", out["port"])
	}
	if out["port_v201"] != float64(8888) {
		t.Fatalf("port_v201 = %v, want 8888", out["port_v201"])
	}
	chargers, ok := out["chargers"].([]any)
	if !ok || len(chargers) != 2 {
		t.Fatalf("chargers = %v, want 2 entries", out["chargers"])
	}
	first := chargers[0].(map[string]any)
	if first["id"] != "garage-left" {
		t.Fatalf("first id = %v, want garage-left (sorted)", first["id"])
	}
	if first["vendor"] != "Charge Amps" || first["model"] != "Dawn" {
		t.Fatalf("vendor/model = %v/%v", first["vendor"], first["model"])
	}
	if first["charging"] != true || first["power_w"] != float64(7400) {
		t.Fatalf("charging/power = %v/%v", first["charging"], first["power_w"])
	}
	if first["last_amps"] != float64(10) || first["version"] != "1.6" {
		t.Fatalf("last_amps/version = %v/%v", first["last_amps"], first["version"])
	}
	// Quarantine state must reach the UI: pending surfaces on the pending
	// charger and, being omitempty, stays absent from the adopted one.
	if _, ok := first["pending"]; ok {
		t.Fatalf("adopted charger should not carry pending, got %v", first["pending"])
	}
	// Capability discovery must reach the UI, and stay tri-state: the probed
	// charger reports its verdict, the unprobed one omits the field so the
	// panel can say "not reported" rather than "cannot be steered".
	if first["steerable"] != true || first["feature_profiles"] != "Core,SmartCharging" {
		t.Fatalf("steerable/profiles = %v/%v", first["steerable"], first["feature_profiles"])
	}
	second := chargers[1].(map[string]any)
	if second["pending"] != true {
		t.Fatalf("pending = %v, want true for garage-right", second["pending"])
	}
	if _, ok := second["steerable"]; ok {
		t.Fatalf("unprobed charger should omit steerable, got %v", second["steerable"])
	}
}

func TestOCPPCompositeScheduleRoute(t *testing.T) {
	srv := New(&Deps{
		OCPPCompositeSchedule: func(_ context.Context, id string, connector int) (ocpp.OutletCompositeSchedule, error) {
			if id == "offline" {
				return ocpp.OutletCompositeSchedule{}, ocpp.ErrCompositeUnavailable
			}
			if id != "garage" || connector != 2 {
				t.Fatalf("unexpected request %q connector %d", id, connector)
			}
			return ocpp.OutletCompositeSchedule{
				Connector: connector, DurationSeconds: 60,
				AcceptedProfile: &ocpp.AcceptedOutletProfile{ProfileID: 3, StackLevel: 2, LimitA: 16},
				Reported:        smartcharging.NewGetCompositeScheduleConfirmation(smartcharging.GetCompositeScheduleStatusRejected),
			}, nil
		},
	})
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/ocpp/chargers/garage/composite-schedule?connector=0", http.StatusBadRequest},
		{"/api/ocpp/chargers/offline/composite-schedule?connector=2", http.StatusNotFound},
		{"/api/ocpp/chargers/garage/composite-schedule?connector=2", http.StatusOK},
	} {
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodPost, tc.path, nil))
		if rr.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d (%s)", tc.path, rr.Code, tc.want, rr.Body.String())
		}
		if tc.want == http.StatusOK {
			var got ocpp.OutletCompositeSchedule
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.AcceptedProfile == nil || got.AcceptedProfile.LimitA != 16 ||
				got.Reported == nil || got.Reported.Status != smartcharging.GetCompositeScheduleStatusRejected {
				t.Fatalf("accepted command and charger verdict were not reported separately: %+v", got)
			}
		}
	}
}

func TestOCPPWatchdogDefaultBypassesLuaRegistry(t *testing.T) {
	var names []string
	srv := New(&Deps{
		OCPPDefault: func(_ context.Context, name string) (bool, error) {
			names = append(names, name)
			return name == "garage:1" || name == "garage:2", nil
		},
	})
	for _, name := range []string{"garage:1", "garage:2"} {
		if err := srv.SendDriverDefault(context.Background(), name); err != nil {
			t.Fatalf("OCPP default for %s: %v", name, err)
		}
	}
	if len(names) != 2 || names[0] != "garage:1" || names[1] != "garage:2" {
		t.Fatalf("default calls: %v", names)
	}
}

func TestOCPPCompositeDiagnosticErrorsAreSanitized(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{
		{&ocpp.CompositeCallError{Code: "NotSupported"}, http.StatusBadGateway, `{"error":"call_error","ocpp_code":"NotSupported"}`},
		{ocpp.ErrCompositeInvalid, http.StatusBadGateway, `{"error":"invalid_response"}`},
		{ocpp.ErrCompositeDisconnected, http.StatusServiceUnavailable, `{"error":"disconnected"}`},
		{ocpp.ErrCompositeBusy, http.StatusConflict, `{"error":"busy"}`},
		{context.DeadlineExceeded, http.StatusGatewayTimeout, `{"error":"timeout"}`},
		{errors.New("private upstream error"), http.StatusBadGateway, `{"error":"transport_error"}`},
	} {
		srv := New(&Deps{OCPPCompositeSchedule: func(context.Context, string, int) (ocpp.OutletCompositeSchedule, error) {
			return ocpp.OutletCompositeSchedule{}, tc.err
		}})
		r := httptest.NewRecorder()
		srv.Handler().ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/api/ocpp/chargers/garage/composite-schedule?connector=1", nil))
		if r.Code != tc.status || strings.TrimSpace(r.Body.String()) != tc.body || r.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("got %d %q, want %d %q", r.Code, r.Body.String(), tc.status, tc.body)
		}
	}
}

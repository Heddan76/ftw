package ocpp

import (
	"context"
	"testing"
	"time"

	"github.com/lorenzodonini/ocpp-go/ocpp1.6/core"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/smartcharging"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/types"

	"github.com/srcfl/ftw/go/internal/telemetry"
)

func TestOCPP16WatchdogSeparatesSocketAndOutletPower(t *testing.T) {
	for _, dual := range []bool{false, true} {
		names := []string{"garage"}
		if dual {
			names = []string{"garage:1", "garage:2"}
		}
		t.Run(names[0], func(t *testing.T) {
			tel := telemetry.NewStore()
			port, srv := startServer(t, tel, names...)
			cp, peer, disconnect := connectCharger(t, srv, port, "garage")
			for i := range names {
				if _, err := cp.StatusNotification(i+1, core.NoError, core.ChargePointStatusPreparing); err != nil {
					t.Fatal(err)
				}
			}
			meter := types.MeterValue{Timestamp: types.NewDateTime(time.Now()), SampledValue: []types.SampledValue{{
				Value: "1500", Measurand: types.MeasurandPowerActiveImport, Unit: types.UnitOfMeasureW,
			}}}
			if _, err := cp.MeterValues(1, []types.MeterValue{meter}); err != nil {
				t.Fatal(err)
			}
			for _, name := range names {
				tel.SetDriverWatchdogTimeout(name, 0)
			}
			readAt := tel.Get(names[0], telemetry.DerEV).UpdatedAt
			tel.WatchdogScan(-time.Second)
			for _, name := range names {
				if tel.DriverHealth(name).IsOnline() || !srv.Handler().IsOnline(name) {
					t.Fatalf("%s: health=%+v, socket=%t", name, tel.DriverHealth(name), srv.Handler().IsOnline(name))
				}
			}
			pause := mustPayload(t, map[string]any{"action": "ev_pause"})
			if err := srv.Command(context.Background(), names[0], pause); err != nil {
				t.Fatal(err)
			}
			for _, name := range names {
				if !tel.DriverHealth(name).IsOnline() {
					t.Fatalf("%s: profile reply did not restore communication health", name)
				}
			}
			if got := tel.Get(names[0], telemetry.DerEV).UpdatedAt; !got.Equal(readAt) {
				t.Fatalf("profile reply changed measurement time from %v to %v", readAt, got)
			}
			if _, err := cp.Heartbeat(); err != nil {
				t.Fatal(err)
			}
			if got := tel.Get(names[0], telemetry.DerEV).UpdatedAt; !got.Equal(readAt) {
				t.Fatal("heartbeat changed Preparing outlet measurement time")
			}
			for _, name := range names {
				if !tel.DriverHealth(name).IsOnline() {
					t.Fatalf("%s: heartbeat did not restore station health", name)
				}
			}
			if dual {
				if got := tel.Get(names[1], telemetry.DerEV); got == nil || got.RawW != 0 {
					t.Fatalf("unmetered second outlet inherited the first outlet power: %+v", got)
				}
				if err := srv.Command(context.Background(), names[1], pause); err != nil {
					t.Fatal(err)
				}
				meter.Timestamp = types.NewDateTime(time.Now().Add(-time.Hour))
				if _, err := cp.MeterValues(2, []types.MeterValue{meter}); err != nil {
					t.Fatal(err)
				}
				if got := tel.Get(names[1], telemetry.DerEV); got == nil || got.RawW != 0 {
					t.Fatalf("delayed sample became current outlet power: %+v", got)
				}
			}

			tx, err := cp.StartTransaction(1, "synthetic", 100, types.NewDateTime(time.Now()))
			if err != nil || tx == nil || tx.TransactionId <= 0 {
				t.Fatalf("start: %+v, %v", tx, err)
			}
			if err := srv.Command(context.Background(), names[0], pause); err != nil {
				t.Fatal(err)
			}
			if err := srv.Command(context.Background(), names[0], mustPayload(t, map[string]any{"action": "ev_resume"})); err != nil {
				t.Fatal(err)
			}

			if _, err := cp.StopTransaction(150, types.NewDateTime(time.Now()), tx.TransactionId); err != nil {
				t.Fatal(err)
			}
			tel.WatchdogScan(-time.Second)
			peer.setStatus(smartcharging.ChargingProfileStatusRejected)
			if err := srv.Command(context.Background(), names[0], pause); err == nil {
				t.Fatal("rejected profile appeared successful")
			}
			if !tel.DriverHealth(names[0]).IsOnline() {
				t.Fatal("valid rejection did not restore communication health")
			}
			disconnect()
			awaitIdentityCondition(t, func() bool { return !srv.Handler().IsOnline("garage") })
			if err := srv.Command(context.Background(), names[0], pause); err == nil {
				t.Fatal("disconnected station accepted a new command")
			}
			connectCharger(t, srv, port, "garage")
			if !srv.Handler().IsOnline(names[0]) || !tel.DriverHealth(names[0]).IsOnline() {
				t.Fatal("reconnect did not restore communication")
			}
		})
	}
}

// Profiles keep the station responsive past a full watchdog window even
// when neither connector sends a transaction or idle MeterValues.
func TestOCPP16ProfileCadenceKeepsCommunicationWithoutIdleMeterValues(t *testing.T) {
	names := []string{"garage:1", "garage:2"}
	tel := telemetry.NewStore()
	port, srv := startServer(t, tel, names...)
	cp, peer, _ := connectCharger(t, srv, port, "garage")
	for i := range names {
		status := core.ChargePointStatusPreparing
		if i == 1 {
			status = core.ChargePointStatusAvailable
		}
		if _, err := cp.StatusNotification(i+1, core.NoError, status); err != nil {
			t.Fatal(err)
		}
		tel.SetDriverWatchdogTimeout(names[i], 0)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	pause := mustPayload(t, map[string]any{"action": "ev_pause"})
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for i := 0; i < 32; i++ {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-tick.C:
		}
		tel.WatchdogScan(time.Minute)
		for _, name := range names {
			if !tel.DriverHealth(name).IsOnline() {
				t.Fatalf("%s went offline before reply %d", name, i+1)
			}
		}
		if err := srv.Command(ctx, names[0], pause); err != nil {
			t.Fatal(err)
		}
	}
	if got := peer.lastLimit(t); got != 0 {
		t.Fatalf("profile limit %v A, want 0 A", got)
	}
	if r := tel.Get(names[0], telemetry.DerEV); r.EVPower.Known {
		t.Fatalf("Preparing outlet picked up power without MeterValues: %+v", r.EVPower)
	}
	outlets := srv.Handler().Snapshot()["garage"].Connectors
	if len(outlets) != 2 || !outlets[0].Connected || outlets[0].Charging || outlets[1].Connected {
		t.Fatalf("profile traffic changed connector states: %+v", outlets)
	}
	for _, tc := range []struct {
		action string
		watts  float64
		capA   float64
		wantA  float64
	}{
		{action: "ev_set_current", watts: 11040, capA: 7, wantA: 7},
		{action: "ev_set_current", watts: 11040, capA: 5.99},
		{action: "ev_resume", capA: 6, wantA: 6},
	} {
		cmd := mustPayload(t, map[string]any{"action": tc.action, "power_w": tc.watts, "cap_amps_per_phase": tc.capA})
		if err := srv.Command(ctx, names[0], cmd); err != nil {
			t.Fatal(err)
		}
		if got := peer.lastLimit(t); got != tc.wantA {
			t.Fatalf("%s with %.2f A cap sent %.2f A, want %.2f A", tc.action, tc.capA, got, tc.wantA)
		}
	}
}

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
				if tel.DriverHealth(name).IsOnline() {
					t.Fatalf("%s: profile reply refreshed the telemetry watchdog", name)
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

			tel.WatchdogScan(-time.Second)
			peer.setStatus(smartcharging.ChargingProfileStatusRejected)
			if err := srv.Command(context.Background(), names[0], pause); err == nil {
				t.Fatal("rejected profile appeared successful")
			}
			if tel.DriverHealth(names[0]).IsOnline() {
				t.Fatal("profile rejection refreshed the telemetry watchdog")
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

package ocpp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lorenzodonini/ocpp-go/ocpp1.6/core"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/smartcharging"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/types"

	"github.com/srcfl/ftw/go/internal/telemetry"
)

func TestProfileCadenceKeepsSafetyWritesAndUsesIndependentLiveness(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		name := "baseline"
		if enabled {
			name = "changes_only"
		}
		t.Run(name, func(t *testing.T) {
			tel := telemetry.NewStore()
			srv := startOCPP(t, Config{Enabled: true, Bind: "127.0.0.1",
				ApprovedIDs: []string{"garage:1"}, DiagnosticProfileChanges: enabled}, tel, false)
			cp, peer, disconnect := connectCharger(t, srv, srv.cfg.Port, "garage")
			if _, err := cp.Heartbeat(); err != nil {
				t.Fatal(err)
			}
			outcomes := 0
			send := func(w float64) error {
				return srv.Dispatch(context.Background(), "garage:1", mustPayload(t, map[string]any{
					"action": "ev_set_current", "power_w": w,
				}), func(error) { outcomes++ })
			}
			if err := send(11040); err != nil {
				t.Fatal(err)
			}
			before := tel.DriverHealth("garage:1").TickCount
			command, _ := tel.CommandEvidence("garage:1", telemetry.DerEV.String())
			if err := send(11040); err != nil {
				t.Fatal(err)
			}
			want := 2
			if enabled {
				want = 1
				if tel.DriverHealth("garage:1").TickCount != before {
					t.Fatal("duplicate fabricated communication evidence")
				}
				after, ok := tel.CommandEvidence("garage:1", telemetry.DerEV.String())
				if !ok || !after.At.Equal(command.At) {
					t.Fatal("duplicate replaced command evidence")
				}
			}
			if peer.count() != want || outcomes != want {
				t.Fatalf("wire profiles=%d outcomes=%d want %d", peer.count(), outcomes, want)
			}
			tx, err := cp.StartTransaction(1, "synthetic", 100, types.NewDateTime(time.Now()))
			if err != nil {
				t.Fatal(err)
			}
			for _, watts := range []float64{8280, 0, 0, 8280} {
				if err := send(watts); err != nil {
					t.Fatal(err)
				}
			}
			want += 4
			if got := srv.Handler().Snapshot()["garage"].Connectors[0].TxID; got != tx.TransactionId {
				t.Fatalf("pause/resume changed transaction ID from %d to %d", tx.TransactionId, got)
			}
			if peer.count() != want {
				t.Fatalf("safety cut or resumed grant skipped: got %d want %d", peer.count(), want)
			}
			srv.handler.mu.Lock()
			srv.handler.chargers["garage"].lastStationCall = time.Now().Add(-time.Hour)
			srv.handler.mu.Unlock()
			if err := send(8280); err != nil || peer.count() != want+1 {
				t.Fatalf("missing independent traffic did not restore writes: %v, %d", err, peer.count())
			}
			if _, err := cp.Heartbeat(); err != nil {
				t.Fatal(err)
			}
			peer.setStatus(smartcharging.ChargingProfileStatusRejected)
			if err := send(6900); err == nil {
				t.Fatal("expected rejection")
			}
			if err := send(6900); err == nil {
				t.Fatal("rejected profile was cached")
			}
			peer.setStatus(smartcharging.ChargingProfileStatusAccepted)
			if err := send(6900); err != nil {
				t.Fatal(err)
			}

			entered, release := make(chan struct{}), make(chan struct{})
			peer.mu.Lock()
			peer.statusFn = func(*smartcharging.SetChargingProfileRequest) smartcharging.ChargingProfileStatus {
				close(entered)
				<-release
				return smartcharging.ChargingProfileStatusAccepted
			}
			peer.mu.Unlock()
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			lower := mustPayload(t, map[string]any{"action": "ev_set_current", "power_w": 6210})
			go func() { done <- srv.Dispatch(ctx, "garage:1", lower, nil) }()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				cancel()
				close(release)
				t.Fatal("lower command did not reach station")
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				close(release)
				t.Fatalf("missing reply = %v", err)
			}
			close(release)
			peer.mu.Lock()
			peer.statusFn = nil
			peer.mu.Unlock()
			want = peer.count() + 1
			if err := send(6210); err != nil || peer.count() != want {
				t.Fatalf("late reply seeded deduplication: %v (%d vs %d)", err, peer.count(), want)
			}

			disconnect()
			awaitIdentityCondition(t, func() bool { return !srv.Handler().IsOnline("garage") })
			if err := send(6210); !errors.Is(err, ErrNotConnected) {
				t.Fatalf("disconnect must prevent writes: %v", err)
			}
			cp2, peer2, _ := connectCharger(t, srv, srv.cfg.Port, "garage")
			if _, err := cp2.Heartbeat(); err != nil {
				t.Fatal(err)
			}
			if err := send(6210); err != nil || peer2.count() != 1 {
				t.Fatalf("new socket must reconfirm the current grant: %v", err)
			}
		})
	}
}

func TestProfileCadenceDoesNotAssumeIndependentOutletStacks(t *testing.T) {
	for _, distinct := range []bool{false, true} {
		tel := telemetry.NewStore()
		srv := startOCPP(t, Config{Enabled: true, Bind: "127.0.0.1",
			ApprovedIDs: []string{"garage:1", "garage:2"}, DiagnosticProfileChanges: true}, tel, false)
		cp, peer, _ := connectCharger(t, srv, srv.cfg.Port, "garage")
		if _, err := cp.StatusNotification(1, core.NoError, core.ChargePointStatusPreparing); err != nil {
			t.Fatal(err)
		}
		srv.handler.mu.Lock()
		srv.handler.chargers["garage"].supportsSecondOutletStack = distinct
		srv.handler.mu.Unlock()
		for _, name := range []string{"garage:1", "garage:2", "garage:1", "garage:2"} {
			err := srv.Dispatch(context.Background(), name, mustPayload(t, map[string]any{
				"action": "ev_set_current", "power_w": 6900,
			}), nil)
			if err != nil {
				t.Fatal(err)
			}
		}
		want := 4
		if distinct {
			want = 2
		}
		if peer.count() != want {
			t.Fatalf("distinct stacks=%t sent %d profiles, want %d", distinct, peer.count(), want)
		}
	}
}

// This model deliberately restarts a six-second settling window when it
// receives a profile. Its clock counts ticks, with no simulator sleeps.
func TestProfileCadenceABIsolatesSyntheticAllocatorSettling(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		srv := startOCPP(t, Config{Enabled: true, Bind: "127.0.0.1",
			ApprovedIDs: []string{"garage:1"}, DiagnosticProfileChanges: enabled}, telemetry.NewStore(), false)
		cp, peer, _ := connectCharger(t, srv, srv.cfg.Port, "garage")
		payload := mustPayload(t, map[string]any{"action": "ev_set_current", "power_w": 11040})
		writeAt, previousCount := 0, 0
		for seconds := 0; seconds <= 12; seconds += 2 {
			if _, err := cp.Heartbeat(); err != nil {
				t.Fatal(err)
			}
			if err := srv.Dispatch(context.Background(), "garage:1", payload, nil); err != nil {
				t.Fatal(err)
			}
			if count := peer.count(); count != previousCount {
				writeAt, previousCount = seconds, count
			}
		}
		settled := 12-writeAt >= 6
		if settled != enabled {
			t.Fatalf("enabled=%t got settled=%t, last modeled write at %d seconds", enabled, settled, writeAt)
		}

		// A charger boot on this socket also invalidates the remembered grant.
		if _, err := cp.BootNotification("Simulated peer", "Synthetic"); err != nil {
			t.Fatal(err)
		}
		if _, err := cp.Heartbeat(); err != nil {
			t.Fatal(err)
		}
		if err := srv.Dispatch(context.Background(), "garage:1", payload, nil); err != nil ||
			peer.count() != previousCount+1 {
			t.Fatalf("boot did not require a new confirmation: %v", err)
		}
	}
}

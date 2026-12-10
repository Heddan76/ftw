package ocpp

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	ocpp16 "github.com/lorenzodonini/ocpp-go/ocpp1.6"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/core"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/smartcharging"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/types"

	"github.com/srcfl/ftw/go/internal/telemetry"
)

// profileReplacementPeer models two possible scopes for replacement of a
// same-purpose, same-stack default. It models only constant relative amp
// defaults and is not an implementation of CC2 firmware.
type profileReplacementPeer struct {
	mu                   sync.Mutex
	replaceAcrossOutlets bool
	maxStack             int
	profiles             map[int]*smartcharging.SetChargingProfileRequest
}

func (p *profileReplacementPeer) OnSetChargingProfile(req *smartcharging.SetChargingProfileRequest) (*smartcharging.SetChargingProfileConfirmation, error) {
	profile := req.ChargingProfile
	if profile == nil || profile.ChargingSchedule == nil || profile.StackLevel > p.maxStack ||
		profile.ChargingProfilePurpose != types.ChargingProfilePurposeTxDefaultProfile ||
		profile.ChargingProfileKind != types.ChargingProfileKindRelative {
		return smartcharging.NewSetChargingProfileConfirmation(smartcharging.ChargingProfileStatusRejected), nil
	}
	schedule := profile.ChargingSchedule
	periods := schedule.ChargingSchedulePeriod
	if schedule.ChargingRateUnit != types.ChargingRateUnitAmperes ||
		len(periods) != 1 || periods[0].StartPeriod != 0 {
		return smartcharging.NewSetChargingProfileConfirmation(smartcharging.ChargingProfileStatusRejected), nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	for id, previous := range p.profiles {
		sameScope := p.replaceAcrossOutlets || previous.ConnectorId == req.ConnectorId
		if sameScope && previous.ChargingProfile.StackLevel == profile.StackLevel {
			delete(p.profiles, id)
		}
	}
	p.profiles[profile.ChargingProfileId] = req
	return smartcharging.NewSetChargingProfileConfirmation(smartcharging.ChargingProfileStatusAccepted), nil
}

func (p *profileReplacementPeer) OnClearChargingProfile(*smartcharging.ClearChargingProfileRequest) (*smartcharging.ClearChargingProfileConfirmation, error) {
	return nil, fmt.Errorf("clear charging profile is outside this fixture")
}

func (p *profileReplacementPeer) OnGetCompositeSchedule(req *smartcharging.GetCompositeScheduleRequest) (*smartcharging.GetCompositeScheduleConfirmation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var selected *types.ChargingProfile
	for _, installed := range p.profiles {
		if installed.ConnectorId != 0 && installed.ConnectorId != req.ConnectorId {
			continue
		}
		candidate := installed.ChargingProfile
		if selected == nil || candidate.StackLevel > selected.StackLevel {
			selected = candidate
		}
	}
	if selected == nil || req.ConnectorId < 1 || req.ConnectorId > 2 ||
		req.ChargingRateUnit != types.ChargingRateUnitAmperes {
		return smartcharging.NewGetCompositeScheduleConfirmation(smartcharging.GetCompositeScheduleStatusRejected), nil
	}
	conf := smartcharging.NewGetCompositeScheduleConfirmation(smartcharging.GetCompositeScheduleStatusAccepted)
	conf.ConnectorId = &req.ConnectorId
	conf.ScheduleStart = types.NewDateTime(time.Now())
	conf.ChargingSchedule = types.NewChargingSchedule(types.ChargingRateUnitAmperes, selected.ChargingSchedule.ChargingSchedulePeriod...)
	conf.ChargingSchedule.Duration = &req.Duration
	return conf, nil
}

func readTestCompositeLimit(t *testing.T, srv *Server, connector int) float64 {
	t.Helper()
	alias, err := srv.sockets.currentID("garage")
	if err != nil {
		t.Fatal(err)
	}
	type reply struct {
		conf *smartcharging.GetCompositeScheduleConfirmation
		err  error
	}
	replies := make(chan reply, 1)
	const duration = 60
	err = srv.cs.GetCompositeSchedule(alias, func(conf *smartcharging.GetCompositeScheduleConfirmation, err error) {
		replies <- reply{conf, err}
	}, connector, duration, func(req *smartcharging.GetCompositeScheduleRequest) {
		req.ChargingRateUnit = types.ChargingRateUnitAmperes
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-replies:
		if result.err != nil {
			t.Fatal(result.err)
		}
		conf := result.conf
		if conf == nil || conf.Status != smartcharging.GetCompositeScheduleStatusAccepted ||
			conf.ConnectorId == nil || *conf.ConnectorId != connector || conf.ScheduleStart == nil {
			t.Fatalf("unexpected composite response for connector %d: %+v", connector, conf)
		}
		schedule := conf.ChargingSchedule
		if schedule == nil || schedule.ChargingRateUnit != types.ChargingRateUnitAmperes ||
			schedule.Duration == nil || *schedule.Duration != duration ||
			len(schedule.ChargingSchedulePeriod) != 1 || schedule.ChargingSchedulePeriod[0].StartPeriod != 0 {
			t.Fatalf("unexpected composite schedule for connector %d: %+v", connector, schedule)
		}
		return schedule.ChargingSchedulePeriod[0].Limit
	case <-time.After(2 * time.Second):
		t.Fatalf("no composite schedule for connector %d", connector)
		return 0
	}
}

func TestOCPP16SameStackProfileReplacementOnTwoOutlets(t *testing.T) {
	testOCPP16ProfileReplacementOnTwoOutlets(t, "1", 1, false)
}

func TestOCPP16DistinctStackProfileReplacementOnTwoOutlets(t *testing.T) {
	testOCPP16ProfileReplacementOnTwoOutlets(t, "2", 2, true)
}

func TestOCPP16UnreportedStackLevelKeepsExistingOutletStack(t *testing.T) {
	for _, report := range []struct{ name, value string }{
		{"missing", ""},
		{"malformed", "unknown"},
	} {
		t.Run(report.name, func(t *testing.T) {
			testOCPP16ProfileReplacementOnTwoOutlets(t, report.value, 1, false)
		})
	}
}

func testOCPP16ProfileReplacementOnTwoOutlets(t *testing.T, reportedMax string, maxStack int, distinctStacks bool) {
	t.Helper()
	for _, model := range []struct {
		name  string
		whole bool
	}{
		{name: "connector_scope"},
		{name: "station_scope", whole: true},
	} {
		for _, first := range []int{1, 2} {
			second := 3 - first
			t.Run(fmt.Sprintf("%s/%d_then_%d", model.name, first, second), func(t *testing.T) {
				port, srv := startServer(t, telemetry.NewStore(), "garage:1", "garage:2")
				peer := &profileReplacementPeer{
					replaceAcrossOutlets: model.whole,
					maxStack:             maxStack,
					profiles:             make(map[int]*smartcharging.SetChargingProfileRequest),
				}
				cp, _, err := dialChargePoint16(t, wsURL(port), "garage", nil, func(cp ocpp16.ChargePoint) {
					cp.SetCoreHandler(&capabilityCP{profiles: "Core,SmartCharging", maxStack: reportedMax})
					cp.SetSmartChargingHandler(peer)
				})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := cp.BootNotification("Simulated peer", "Synthetic"); err != nil {
					t.Fatal(err)
				}
				if verdict := waitSteerable(t, srv, "garage"); verdict.Steerable == nil || !*verdict.Steerable {
					t.Fatal("capability probe did not settle")
				}
				set := func(outlet int, amps int) {
					t.Helper()
					name := fmt.Sprintf("garage:%d", outlet)
					err := srv.Command(context.Background(), name, mustPayload(t, map[string]any{
						"action": "ev_set_current", "power_w": amps * 690, "voltage": 230, "site_phases": 3,
					}))
					if err != nil {
						t.Fatalf("connector %d rejected %d A: %v", outlet, amps, err)
					}
					wantStack := 1
					if distinctStacks && outlet == 2 {
						wantStack = 2
					}
					peer.mu.Lock()
					installed := peer.profiles[outlet+1]
					peer.mu.Unlock()
					if installed == nil || installed.ConnectorId != outlet || installed.ChargingProfile.StackLevel != wantStack {
						t.Fatalf("connector %d got profile %+v, want stack %d", outlet, installed, wantStack)
					}
				}
				check := func(outlet int, want float64) {
					t.Helper()
					if got := readTestCompositeLimit(t, srv, outlet); got != want {
						t.Fatalf("connector %d composite limit = %g A, want %g A", outlet, got, want)
					}
				}

				// Leave a lower-stack zero default in place to expose what a
				// displaced outlet profile falls back to.
				if err := srv.Command(context.Background(), "garage", mustPayload(t, map[string]any{"action": "ev_pause"})); err != nil {
					t.Fatal(err)
				}
				check(first, 0)
				check(second, 0)
				set(first, 16)
				check(first, 16)
				check(second, 0)
				set(second, 10)
				if model.whole && !distinctStacks {
					check(first, 0)
				} else {
					check(first, 16)
				}
				check(second, 10)

				// Replace the first outlet's old ID and inspect both outlets.
				set(first, 12)
				check(first, 12)
				if model.whole && !distinctStacks {
					check(second, 0)
				} else {
					check(second, 10)
				}
				if distinctStacks {
					set(second, 8)
					check(first, 12)
					check(second, 8)
				}
			})
		}
	}
}

func TestOCPP16AcceptedRegistrationReconnectDoesNotTriggerBoot(t *testing.T) {
	port, srv := startServer(t, telemetry.NewStore(), "garage")
	h := srv.Handler()
	h.mu.Lock()
	// Leave ample time for the peer's voluntary cold boot.
	h.identityProbeTiming = identityProbeTiming{time.Hour, time.Second, time.Minute}
	h.mu.Unlock()

	cp, disconnect, err := dialChargePoint16(t, wsURL(port), "garage", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := cp.BootNotification("Simulated peer", "Synthetic", func(req *core.BootNotificationRequest) {
		req.ChargePointSerialNumber = "initial"
	})
	if err != nil || boot == nil || boot.Status != core.RegistrationStatusAccepted {
		t.Fatalf("initial boot was not accepted: %+v, %v", boot, err)
	}
	disconnect()
	awaitIdentityCondition(t, func() bool { return !h.IsOnline("garage") })
	h.mu.Lock()
	h.identityProbeTiming = identityProbeTiming{time.Millisecond, time.Second, time.Minute}
	h.mu.Unlock()

	requests := make(chan string, 10)
	// Same logical charge point, new transport, and no new boot.
	cp, _, err = dialChargePoint16(t, wsURL(port), "garage", nil, func(cp ocpp16.ChargePoint) {
		cp.SetRemoteTriggerHandler(bootTrigger16{requested: requests})
	})
	if err != nil {
		t.Fatal(err)
	}
	awaitIdentityCondition(t, func() bool { return h.IsOnline("garage") })
	h.mu.Lock()
	probeScheduled := h.chargers["garage"].identityProbeTimer != nil
	h.mu.Unlock()
	if probeScheduled {
		t.Error("reconnect scheduled a boot trigger after registration")
	}
	if _, ok := h.CurrentIdentity("garage"); ok {
		t.Fatal("reconnect trusted historical hardware identity")
	}
	select {
	case got := <-requests:
		t.Fatalf("reconnect sent unexpected trigger %q", got)
	case <-time.After(100 * time.Millisecond):
	}

	boot, err = cp.BootNotification("Simulated peer", "Synthetic", func(req *core.BootNotificationRequest) {
		req.ChargePointSerialNumber = "fresh"
	})
	if err != nil || boot == nil || boot.Status != core.RegistrationStatusAccepted {
		t.Fatalf("voluntary boot was not accepted: %+v, %v", boot, err)
	}
	if got, ok := h.CurrentIdentity("garage"); !ok || got.Serial != "fresh" {
		t.Fatalf("voluntary boot identity = %+v, %v", got, ok)
	}
}

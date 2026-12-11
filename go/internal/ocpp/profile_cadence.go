package ocpp

import (
	"errors"
	"log/slog"
	"time"
)

var errProfileUnchanged = errors.New("ocpp: identical confirmed profile retained")

// cadenceProfile identifies the wire fields that vary for the fixed 1.6
// Relative TxDefaultProfile format. Zero phases means the field is omitted.
type cadenceProfile struct {
	target profileTarget
	amps   float64
	phases int
}

type cadenceAttempt struct {
	profile  cadenceProfile
	epoch    uint64
	eligible bool
}

func (s *chargerState) invalidateProfileCadence() {
	s.cadenceProfiles = [2]*cadenceProfile{}
	s.cadenceEpoch++
}

func (s *chargerState) resetProfileCadence() {
	s.invalidateProfileCadence()
	s.lastStationCall = time.Time{}
}

// prepareCadence runs while the station's profile slot is held. Exclude
// shared-scope profiles and require distinct advertised stacks on split
// stations before treating the outlet writes as independent.
func (s *Server) prepareCadence(alias string, target profileTarget, amps float64, phases *int, allowSkip bool) (cadenceAttempt, error) {
	watchdog := time.Minute
	if s.cfg.WatchdogTimeout != nil {
		if configured := s.cfg.WatchdogTimeout(); configured > 0 {
			watchdog = configured
		}
	}
	p := cadenceProfile{target: target, amps: amps}
	if phases != nil {
		p.phases = *phases
	}
	h := s.handler
	return boundCall(s.sockets, alias, func(id string) (cadenceAttempt, error) {
		if target.connector >= 1 && target.connector <= 2 {
			name := ConnectorAddress(id, target.connector)
			if health := h.tel.DriverHealth(name); health != nil && health.WatchdogTimeoutOverride > 0 {
				watchdog = health.WatchdogTimeoutOverride
			}
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		state := h.chargersLocked(id)
		slot := target.connector - 1
		if state.version != Version16 || slot < 0 || slot >= len(state.cadenceProfiles) ||
			target.profileID != ftwProfileID+target.connector || !h.split[id][target.connector] ||
			(len(h.split[id]) > 1 && (!state.supportsSecondOutletStack ||
				target.stackLevel != ftwOutletStackLevel+slot)) {
			state.cadenceProfiles = [2]*cadenceProfile{}
			return cadenceAttempt{}, nil
		}

		// Leave time for the ordinary two-second tick to resume actual
		// writes before the watchdog deadline if independent traffic stops.
		lease := min(time.Duration(h.heartbeatIntervalS)*time.Second+2*time.Second, watchdog-4*time.Second)
		previous := state.cadenceProfiles[slot]
		if allowSkip && amps > 0 && previous != nil && *previous == p &&
			!state.lastStationCall.IsZero() && time.Since(state.lastStationCall) < lease {
			if logWatchdogTraffic {
				slog.Info("ocpp profile duplicate skipped", "connector", target.connector, "amps", amps)
			}
			return cadenceAttempt{}, errProfileUnchanged
		}
		// The attempted write may have taken effect even if its answer is lost.
		state.cadenceProfiles[slot] = nil
		return cadenceAttempt{profile: p, epoch: state.cadenceEpoch, eligible: allowSkip && amps > 0}, nil
	})
}

func (s *Server) confirmCadence(alias string, attempt cadenceAttempt) {
	_, _ = boundCall(s.sockets, alias, func(id string) (bool, error) {
		h := s.handler
		h.mu.Lock()
		defer h.mu.Unlock()
		state := h.chargersLocked(id)
		if state.cadenceEpoch == attempt.epoch {
			state.cadenceProfiles[attempt.profile.target.connector-1] = &attempt.profile
		}
		return true, nil
	})
}

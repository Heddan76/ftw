package ocpp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lorenzodonini/ocpp-go/ocpp1.6/smartcharging"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/types"
)

const compositeDurationSeconds = 60

var (
	ErrCompositeUnavailable = errors.New("no online, adopted OCPP 1.6 charge point")
	ErrCompositeBusy        = errors.New("an OCPP composite schedule query is already in progress")
)

// AcceptedOutletProfile is the most recent explicit outlet profile accepted
// on this socket. It is not a measurement or an effective schedule.
type AcceptedOutletProfile struct {
	ProfileID    int       `json:"profile_id"`
	StackLevel   int       `json:"stack_level"`
	LimitA       float64   `json:"limit_a"`
	NumberPhases *int      `json:"number_phases,omitempty"`
	AcceptedAt   time.Time `json:"accepted_at"`
}

// OutletCompositeSchedule keeps the charger response separate from FTW's
// accepted profile at query time. Local and transaction limits can differ.
type OutletCompositeSchedule struct {
	Connector       int                                             `json:"connector"`
	DurationSeconds int                                             `json:"duration_seconds"`
	AcceptedProfile *AcceptedOutletProfile                          `json:"accepted_profile,omitempty"`
	Reported        *smartcharging.GetCompositeScheduleConfirmation `json:"reported"`
}

func (s *Server) recordAcceptedOutletProfile(alias string, target profileTarget, amps float64, phases *int) {
	_, _ = boundCall(s.sockets, alias, func(id string) (bool, error) {
		h := s.handler
		h.mu.Lock()
		defer h.mu.Unlock()
		h.chargersLocked(id).acceptedOutletProfiles[target.connector-1] = &AcceptedOutletProfile{
			ProfileID: target.profileID, StackLevel: target.stackLevel, LimitA: amps,
			NumberPhases: phases, AcceptedAt: time.Now().UTC(),
		}
		return true, nil
	})
}

// CompositeSchedule makes a bounded, on-demand read of one outlet. It does
// not participate in dispatch. At most one diagnostic query can be outstanding
// on the server, including when its HTTP caller has stopped waiting.
func (s *Server) CompositeSchedule(ctx context.Context, id string, connector int) (OutletCompositeSchedule, error) {
	var result OutletCompositeSchedule
	if connector != 1 && connector != 2 {
		return result, fmt.Errorf("composite schedule requires connector 1 or 2")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	alias, err := s.sockets.currentID(id)
	if err != nil {
		return result, ErrCompositeUnavailable
	}
	readProfile := func(id string) (*AcceptedOutletProfile, error) {
		h := s.handler
		h.mu.Lock()
		defer h.mu.Unlock()
		state := h.chargers[id]
		if state == nil || !state.online || state.version != Version16 || !h.adoptedLocked(id) {
			return nil, ErrCompositeUnavailable
		}
		return state.acceptedOutletProfiles[connector-1], nil
	}
	accepted, err := boundCall(s.sockets, alias, readProfile)
	if err != nil {
		return result, ErrCompositeUnavailable
	}
	if !s.compositeQuery.CompareAndSwap(false, true) {
		return result, ErrCompositeBusy
	}

	type reply struct {
		response *smartcharging.GetCompositeScheduleConfirmation
		err      error
	}
	replies := make(chan reply, 1)
	go func() {
		err := s.cs.GetCompositeSchedule(alias, func(response *smartcharging.GetCompositeScheduleConfirmation, err error) {
			s.compositeQuery.Store(false)
			replies <- reply{response, err}
		}, connector, compositeDurationSeconds, func(req *smartcharging.GetCompositeScheduleRequest) {
			req.ChargingRateUnit = types.ChargingRateUnitAmperes
		})
		if err != nil {
			s.compositeQuery.Store(false)
			replies <- reply{err: err}
		}
	}()

	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	select {
	case <-ctx.Done():
		return result, ctx.Err()
	case r := <-replies:
		if r.err != nil {
			return result, r.err
		}
		if _, err := boundCall(s.sockets, alias, readProfile); err != nil {
			return result, ErrCompositeUnavailable
		}
		if r.response == nil || (r.response.Status == smartcharging.GetCompositeScheduleStatusAccepted &&
			(r.response.ConnectorId == nil || *r.response.ConnectorId != connector || r.response.ChargingSchedule == nil)) {
			return result, errors.New("invalid OCPP composite schedule response")
		}
		return OutletCompositeSchedule{
			Connector: connector, DurationSeconds: compositeDurationSeconds,
			AcceptedProfile: accepted, Reported: r.response,
		}, nil
	}
}

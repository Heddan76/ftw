package ocpp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	sdk "github.com/lorenzodonini/ocpp-go/ocpp"

	"github.com/lorenzodonini/ocpp-go/ocpp1.6/smartcharging"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/types"
)

const compositeDurationSeconds = 60

var (
	ErrCompositeUnavailable  = errors.New("no online, adopted OCPP 1.6 charge point")
	ErrCompositeBusy         = errors.New("an OCPP composite schedule query is already in progress")
	ErrCompositeDisconnected = errors.New("OCPP charge point disconnected during the query")
	ErrCompositeInvalid      = errors.New("invalid OCPP composite schedule response")
	ErrCompositeTransport    = errors.New("OCPP composite schedule transport failed")
)

// CompositeCallError exposes the protocol code without the station's
// free-text description or details.
type CompositeCallError struct {
	Code string
}

func (e *CompositeCallError) Error() string { return "OCPP CALLERROR: " + e.Code }

func safeCallErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var protocol *sdk.Error
	if !errors.As(err, &protocol) {
		return "Unknown"
	}
	switch code := string(protocol.Code); code {
	case "NotImplemented", "NotSupported", "InternalError", "ProtocolError", "SecurityError",
		"FormationViolation", "FormatViolation", "PropertyConstraintViolation",
		"OccurrenceConstraintViolation", "OccurenceConstraintViolation", "TypeConstraintViolation", "GenericError":
		return code
	default:
		return "Unknown"
	}
}

type compositeAttempt struct {
	alias       string
	messageID   atomic.Pointer[string]
	callError   atomic.Bool
	writeFailed atomic.Bool
	invalid     chan struct{}
}

func (g *guardedServer) activeComposite(alias string) *compositeAttempt {
	if g.compositeQuery != nil {
		if query := g.compositeQuery.Load(); query != nil && query.alias == alias {
			return query
		}
	}
	return nil
}

// Only the frame envelope is inspected. No payload, IDs, or peer text is logged.
func ocppFrameHeader(data []byte) (kind int, id, action string) {
	var fields []json.RawMessage
	if json.Unmarshal(data, &fields) != nil || len(fields) < 2 ||
		json.Unmarshal(fields[0], &kind) != nil || json.Unmarshal(fields[1], &id) != nil {
		return 0, "", ""
	}
	if kind == 2 && len(fields) > 2 {
		_ = json.Unmarshal(fields[2], &action)
	}
	return kind, id, action
}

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

// recordAcceptedOutletProfile is called with the current socket bound.
func (s *Server) recordAcceptedOutletProfile(id string, target profileTarget, amps float64, phases *int) {
	h := s.handler
	h.mu.Lock()
	defer h.mu.Unlock()
	h.chargersLocked(id).acceptedOutletProfiles[target.connector-1] = &AcceptedOutletProfile{
		ProfileID: target.profileID, StackLevel: target.stackLevel, LimitA: amps,
		NumberPhases: phases, AcceptedAt: time.Now().UTC(),
	}
}

// CompositeSchedule makes a bounded, on-demand read of one outlet. It does
// not participate in dispatch. At most one diagnostic query can be outstanding
// on the server, including when its HTTP caller has stopped waiting.
func (s *Server) CompositeSchedule(ctx context.Context, id string, connector int) (result OutletCompositeSchedule, resultErr error) {
	startedAt := time.Now()
	if logWatchdogTraffic {
		defer func() {
			outcome := "error"
			code := ""
			var call *CompositeCallError
			switch {
			case resultErr == nil:
				outcome = string(result.Reported.Status)
			case errors.As(resultErr, &call):
				outcome, code = "call_error", call.Code
			case errors.Is(resultErr, ErrCompositeBusy):
				outcome = "busy"
			case errors.Is(resultErr, ErrCompositeUnavailable):
				outcome = "unavailable"
			case errors.Is(resultErr, ErrCompositeDisconnected):
				outcome = "disconnected"
			case errors.Is(resultErr, ErrCompositeInvalid):
				outcome = "invalid_response"
			case errors.Is(resultErr, context.DeadlineExceeded):
				outcome = "timeout"
			case errors.Is(resultErr, context.Canceled):
				outcome = "canceled"
			case errors.Is(resultErr, ErrCompositeTransport):
				outcome = "transport_error"
			}
			slog.Info("ocpp composite schedule result", "connector", connector, "outcome", outcome,
				"ocpp_code", code, "elapsed_ms", time.Since(startedAt).Milliseconds())
		}()
	}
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
	query := &compositeAttempt{alias: alias, invalid: make(chan struct{}, 1)}
	if !s.compositeQuery.CompareAndSwap(nil, query) {
		return result, ErrCompositeBusy
	}

	if logWatchdogTraffic {
		slog.Info("ocpp composite schedule request", "connector", connector,
			"duration_s", compositeDurationSeconds, "unit", "A")
	}
	type reply struct {
		response *smartcharging.GetCompositeScheduleConfirmation
		err      error
	}
	replies := make(chan reply, 1)
	go func() {
		err := s.cs.GetCompositeSchedule(alias, func(response *smartcharging.GetCompositeScheduleConfirmation, err error) {
			s.compositeQuery.CompareAndSwap(query, nil)
			replies <- reply{response, err}
		}, connector, compositeDurationSeconds, func(req *smartcharging.GetCompositeScheduleRequest) {
			req.ChargingRateUnit = types.ChargingRateUnitAmperes
		})
		if err != nil {
			s.compositeQuery.CompareAndSwap(query, nil)
			replies <- reply{err: err}
		}
	}()

	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	select {
	case <-query.invalid:
		// The SDK still owns this request until a reply, timeout or disconnect.
		return result, ErrCompositeInvalid
	case <-ctx.Done():
		if current, _ := s.sockets.currentID(id); current != alias {
			return result, ErrCompositeDisconnected
		}
		return result, ctx.Err()
	case r := <-replies:
		if current, _ := s.sockets.currentID(id); current != alias {
			return result, ErrCompositeDisconnected
		}
		if r.err != nil {
			if query.callError.Load() && !query.writeFailed.Load() {
				return result, &CompositeCallError{Code: safeCallErrorCode(r.err)}
			}
			var protocol *sdk.Error
			if errors.As(r.err, &protocol) && protocol.Description == "Request timed out" {
				return result, context.DeadlineExceeded
			}
			return result, ErrCompositeTransport
		}
		if _, err := boundCall(s.sockets, alias, readProfile); err != nil {
			return result, ErrCompositeDisconnected
		}
		if r.response == nil || (r.response.Status == smartcharging.GetCompositeScheduleStatusAccepted &&
			(r.response.ConnectorId == nil || *r.response.ConnectorId != connector || r.response.ScheduleStart == nil || r.response.ChargingSchedule == nil)) {
			return result, ErrCompositeInvalid
		}
		return OutletCompositeSchedule{
			Connector: connector, DurationSeconds: compositeDurationSeconds,
			AcceptedProfile: accepted, Reported: r.response,
		}, nil
	}
}

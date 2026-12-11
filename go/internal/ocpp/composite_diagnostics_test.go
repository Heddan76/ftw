package ocpp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/srcfl/ftw/go/internal/telemetry"
)

func TestCompositeScheduleWireOutcomes(t *testing.T) {
	for _, outcome := range []string{"Rejected", "NotSupported", "invalid_result", "invalid_wire", "timeout_and_busy", "disconnect"} {
		t.Run(outcome, func(t *testing.T) {
			port, srv := startServer(t, telemetry.NewStore(), "garage:1")
			dialer := websocket.Dialer{Subprotocols: []string{"ocpp1.6"}, HandshakeTimeout: 2 * time.Second}
			peer, _, err := dialer.Dial(wsURL(port)+"/garage", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			if err := peer.SetReadDeadline(time.Now().Add(4 * time.Second)); err != nil {
				t.Fatal(err)
			}
			awaitIdentityCondition(t, func() bool { return srv.Handler().IsOnline("garage") })
			type reply struct {
				result OutletCompositeSchedule
				err    error
			}
			done := make(chan reply, 1)
			deadline := 4 * time.Second
			if outcome == "timeout_and_busy" {
				deadline = time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), deadline)
			defer cancel()
			go func() {
				result, err := srv.CompositeSchedule(ctx, "garage", 1)
				done <- reply{result, err}
			}()
			var id string
			for {
				_, frame, err := peer.ReadMessage()
				if err != nil {
					t.Fatal(err)
				}
				kind, wireID, action := ocppFrameHeader(frame)
				if kind != 2 {
					continue
				}
				if action != "GetCompositeSchedule" {
					if err := peer.WriteJSON([]any{4, wireID, "NotSupported", "", map[string]any{}}); err != nil {
						t.Fatal(err)
					}
					continue
				}
				var fields []json.RawMessage
				var req struct {
					Connector int    `json:"connectorId"`
					Duration  int    `json:"duration"`
					Unit      string `json:"chargingRateUnit"`
				}
				if json.Unmarshal(frame, &fields) != nil || len(fields) != 4 ||
					json.Unmarshal(fields[3], &req) != nil || req.Connector != 1 || req.Duration != 60 || req.Unit != "A" {
					t.Fatalf("unexpected composite request: %s", frame)
				}
				id = wireID
				break
			}

			var wireReply []any
			var wantErr error
			switch outcome {
			case "Rejected":
				wireReply = []any{3, id, map[string]string{"status": "Rejected"}}
			case "NotSupported":
				wireReply = []any{4, id, "NotSupported", "private vendor details", map[string]string{"token": "test-secret"}}
			case "invalid_result":
				wireReply = []any{3, id, map[string]any{"status": "Accepted", "connectorId": 2}}
				wantErr = ErrCompositeInvalid
			case "invalid_wire":
				wireReply = []any{3, id, map[string]int{"status": 7}}
				wantErr = ErrCompositeInvalid
			case "timeout_and_busy":
				if _, err := srv.CompositeSchedule(context.Background(), "garage", 1); !errors.Is(err, ErrCompositeBusy) {
					t.Fatalf("parallel query = %v, want busy", err)
				}
				wantErr = context.DeadlineExceeded
			case "disconnect":
				_ = peer.Close()
				wantErr = ErrCompositeDisconnected
			}
			if wireReply != nil {
				if err := peer.WriteJSON(wireReply); err != nil {
					t.Fatal(err)
				}
			}
			got := <-done
			if outcome == "NotSupported" {
				var call *CompositeCallError
				if !errors.As(got.err, &call) || call.Code != "NotSupported" || got.err.Error() != "OCPP CALLERROR: NotSupported" {
					t.Fatalf("unexpected error: %v", got.err)
				}
				return
			}
			if !errors.Is(got.err, wantErr) {
				t.Fatalf("got %v, want %v", got.err, wantErr)
			}
			if outcome == "Rejected" && (got.result.Reported == nil || got.result.Reported.Status != "Rejected") {
				t.Fatalf("lost charger rejection: %+v", got.result)
			}
		})
	}
}

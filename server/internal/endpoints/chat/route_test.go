package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	chatagent "github.com/somtoJF/flightGIS/internal/agents/chat"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/endpoints/auth"
	"github.com/somtoJF/flightGIS/internal/model"
)

var (
	theatre = model.Location{LocationName: "National Theatre, Lagos", Coordinates: model.Coordinates{Lng: 3.38, Lat: 6.52}, Attribution: "Geoapify"}
	park    = model.Location{LocationName: "Freedom Park, Lagos", Coordinates: model.Coordinates{Lng: 3.4, Lat: 6.45}, Attribution: "Geoapify"}
	museum  = model.Location{LocationName: "National Museum, Lagos", Coordinates: model.Coordinates{Lng: 3.402, Lat: 6.446}, Attribution: "Geoapify"}
)

type routeTestAgent struct{}

func (routeTestAgent) Start(_ context.Context, prompt string) (chatagent.Turn, error) {
	turn := chatagent.Turn{Title: "Lagos", Reply: "Approve the location choices."}
	turn.StartChoices = model.LocationChoices{theatre, museum}
	turn.Metadata = &model.RouteMetadata{
		Start: &model.EndpointUpdate{Query: "Theatre"},
		End:   &model.EndpointUpdate{Query: "Park", Resolved: &park},
	}
	if prompt == "both ambiguous" {
		turn.EndChoices = model.LocationChoices{park, museum}
		turn.Metadata.End.Resolved = nil
	}
	return turn, nil
}

func (routeTestAgent) Reply(ctx context.Context, prompt string, _ tools.ChatHistory, state tools.RouteState) (chatagent.Turn, error) {
	switch prompt {
	case "fail approval":
		return chatagent.Turn{}, errors.New("test completion failure")
	case "replace start":
		turn := chatagent.Turn{Reply: "Approve the new start."}
		turn.StartChoices = model.LocationChoices{museum, theatre}
		turn.Metadata = &model.RouteMetadata{Start: &model.EndpointUpdate{Query: "Museum"}}
		return turn, nil
	}
	turn := chatagent.Turn{Reply: "Approve any remaining choices."}
	if state.Start.Resolved != nil && state.End.Resolved != nil {
		route := tools.NewRouteTools(tools.NewGeoapify(""), state)
		args, err := json.Marshal(map[string]model.Coordinates{
			"start": state.Start.Resolved.Coordinates, "end": state.End.Resolved.Coordinates,
		})
		if err != nil {
			return turn, err
		}
		_, _, err = route.Call(ctx, types.ToolCall{Name: "ComputeRoute", Arguments: string(args)})
		turn.RouteTurn = route.Turn
		return turn, err
	}
	return turn, nil
}

func TestRouteApprovalReplay(t *testing.T) {
	db, migrations := chatTestDB(t)
	router := gin.New()
	sessions := auth.NewEndpoint(db, "route-test-secret", false)
	sessions.RegisterRoutes(router)
	NewEndpoint(db, routeTestAgent{}, testOrigin).RegisterRoutes(router, sessions.RequireUser)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := testSession(t, server.URL, "route-owner")

	for _, scenario := range []string{"single match retained", "partial approval", "both ambiguous"} {
		t.Run(scenario, func(t *testing.T) {
			prompt := scenario
			if scenario == "partial approval" {
				prompt = "both ambiguous"
			}
			var created struct{ ChatID uuid.UUID }
			postJSON(t, client, server.URL+"/chats", fmt.Sprintf(`{"messageText":%q}`, prompt), 201, &created)
			socketURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/chats/" + created.ChatID.String() + "/messages"
			conn := dialChat(t, socketURL, client, testOrigin, 101)
			initial := readEvent(t, conn, "history").History
			offer := initial.Messages[1]
			if len(offer.StartChoices) != 2 || offer.StartChoices[0] != theatre ||
				initial.Messages[0].StartChoices != nil || initial.Messages[0].EndChoices != nil ||
				initial.Messages[0].StartAnswer != nil || initial.Messages[0].EndAnswer != nil || initial.Messages[0].FlightRoute != nil {
				t.Fatalf("unexpected initial transcript: %+v", initial)
			}
			var nullFields bool
			err := db.Raw("SELECT start_choices IS NULL AND end_choices IS NULL AND start_answer IS NULL AND end_answer IS NULL AND flight_route IS NULL AND route_metadata IS NULL FROM messages WHERE id_external = ?", initial.Messages[0].IdExternal).Scan(&nullFields).Error
			if err != nil || !nullFields {
				t.Fatalf("legacy-shaped message did not store SQL NULLs: %v", err)
			}

			index := 0
			start := &answerRequest{MessageID: offer.IdExternal, ChoiceIndex: &index}
			end := &answerRequest{MessageID: offer.IdExternal, ChoiceIndex: &index}
			send := func(request messageRequest) {
				t.Helper()
				if err := wsjson.Write(t.Context(), conn, request); err != nil {
					t.Fatal(err)
				}
			}
			send(messageRequest{MessageText: "approve", StartAnswer: &answerRequest{MessageID: offer.IdExternal}})
			readEvent(t, conn, "error")
			send(messageRequest{MessageText: "approve", StartAnswer: &answerRequest{MessageID: uuid.New(), ChoiceIndex: &index}})
			readEvent(t, conn, "error")
			send(messageRequest{MessageText: "fail approval", StartAnswer: start})
			readEvent(t, conn, "error")

			request := messageRequest{MessageText: "approve"}
			wantMessages := 4
			switch scenario {
			case "single match retained":
				request.StartAnswer = start
			case "partial approval":
				request.EndAnswer = end
				send(request)
				user := readEvent(t, conn, "user_message").Message
				assistant := readEvent(t, conn, "assistant_message").Message
				if user.StartAnswer != nil || user.EndAnswer == nil || user.EndAnswer.Location != park || assistant.FlightRoute != nil {
					t.Fatalf("unexpected partial approval: %+v %+v", user, assistant)
				}
				reopened := dialChat(t, socketURL, client, testOrigin, 101)
				if transcript := readEvent(t, reopened, "history").History; len(transcript.Messages) != 4 ||
					len(transcript.Messages[1].StartChoices) != 2 || transcript.Messages[2].EndAnswer == nil {
					t.Fatalf("pending offer and answer lost on reconnect: %+v", transcript)
				}
				request.StartAnswer, request.EndAnswer = start, nil
				wantMessages += 2
			case "both ambiguous":
				request.StartAnswer, request.EndAnswer = start, end
			}
			send(request)
			user := readEvent(t, conn, "user_message").Message
			preview := readEvent(t, conn, "assistant_message").Message
			if user.StartAnswer == nil || user.StartAnswer.Location != theatre || user.StartAnswer.MessageID != offer.IdExternal ||
				preview.FlightRoute == nil || preview.FlightRoute.Geometry.Coordinates != [2][2]float64{{3.38, 6.52}, {3.4, 6.45}} {
				t.Fatalf("unexpected approval or route: %+v %+v", user, preview)
			}
			if scenario == "both ambiguous" && (user.EndAnswer == nil || user.EndAnswer.Location != park) {
				t.Fatalf("destination approval missing: %+v", user)
			}
			send(request)
			readEvent(t, conn, "error")

			reconnected := dialChat(t, socketURL, client, testOrigin, 101)
			saved := readEvent(t, reconnected, "history").History.Messages
			if len(saved) != wantMessages || *saved[len(saved)-1].FlightRoute != *preview.FlightRoute ||
				*saved[len(saved)-2].StartAnswer != *user.StartAnswer || saved[1].StartChoices[0] != theatre {
				t.Fatalf("unexpected replay: %+v", saved)
			}
			var stored model.Message
			if err := db.Where("id_external = ?", offer.IdExternal).First(&stored).Error; err != nil ||
				stored.RouteMetadata == nil || stored.RouteMetadata.Start.Query != "Theatre" {
				t.Fatalf("endpoint metadata did not round trip: %+v, %v", stored.RouteMetadata, err)
			}
			if scenario == "single match retained" && (stored.RouteMetadata.End.Resolved == nil || *stored.RouteMetadata.End.Resolved != park) {
				t.Fatal("the unambiguous endpoint was lost")
			}

			sendTestMessage(t, conn, "replace start")
			readEvent(t, conn, "user_message")
			newOffer := readEvent(t, conn, "assistant_message").Message
			send(messageRequest{MessageText: "approve stale", StartAnswer: start})
			readEvent(t, conn, "error")
			send(messageRequest{MessageText: "approve new", StartAnswer: &answerRequest{MessageID: newOffer.IdExternal, ChoiceIndex: &index}})
			readEvent(t, conn, "user_message")
			newPreview := readEvent(t, conn, "assistant_message").Message
			if newPreview.FlightRoute == nil || newPreview.FlightRoute.Geometry.Coordinates[0] != [2]float64{3.402, 6.446} {
				t.Fatalf("replacement start was lost: %+v", newPreview)
			}
		})
	}
	if err := migrations.Steps(-1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(); err != nil {
		t.Fatal(err)
	}
}

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"slices"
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
	turn.EndpointChoices = model.EndpointChoices{{SlotID: "start", Name: model.EndpointChoiceNameStartChoice, RequestedLabel: "Theatre", Choices: model.LocationChoices{theatre, museum}}}
	turn.Metadata = &model.RouteMetadata{Updates: []model.SlotUpdate{
		{SlotID: "start", Name: model.EndpointChoiceNameStartChoice, EndpointUpdate: model.EndpointUpdate{Query: "Theatre"}},
		{SlotID: "destination", Name: model.EndpointChoiceNameEndChoice, EndpointUpdate: model.EndpointUpdate{Query: "Park", Resolved: &park}},
	}}
	if prompt == "both ambiguous" {
		turn.EndpointChoices = append(turn.EndpointChoices, model.EndpointChoice{SlotID: "destination", Name: model.EndpointChoiceNameEndChoice, RequestedLabel: "Park", Choices: model.LocationChoices{park, museum}})
		turn.Metadata.Updates[1].Resolved = nil
	}
	return turn, nil
}

func (routeTestAgent) Reply(ctx context.Context, prompt string, _ tools.ChatHistory, state tools.RouteState) (chatagent.Turn, error) {
	switch prompt {
	case "fail approval":
		return chatagent.Turn{}, errors.New("test completion failure")
	case "replace start":
		turn := chatagent.Turn{Reply: "Approve the new start."}
		turn.EndpointChoices = model.EndpointChoices{{SlotID: "start", Name: model.EndpointChoiceNameStartChoice, RequestedLabel: "Museum", Choices: model.LocationChoices{museum, theatre}}}
		turn.Metadata = &model.RouteMetadata{Updates: []model.SlotUpdate{
			{SlotID: "start", Name: model.EndpointChoiceNameStartChoice, EndpointUpdate: model.EndpointUpdate{Query: "Museum"}},
		}}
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
			if len(offer.EndpointChoices) < 1 || len(offer.EndpointChoices[0].Choices) != 2 || offer.EndpointChoices[0].Choices[0] != theatre ||
				initial.Messages[0].StartChoices != nil || initial.Messages[0].EndChoices != nil ||
				initial.Messages[0].EndpointChoices != nil || initial.Messages[0].EndpointAnswers != nil || initial.Messages[0].FlightRoute != nil {
				t.Fatalf("unexpected initial transcript: %+v", initial)
			}
			var nullFields bool
			err := db.Raw("SELECT start_choices IS NULL AND end_choices IS NULL AND start_answer IS NULL AND end_answer IS NULL AND flight_route IS NULL AND route_metadata IS NULL AND endpoint_choices IS NULL AND endpoint_answers IS NULL FROM messages WHERE id_external = ?", initial.Messages[0].IdExternal).Scan(&nullFields).Error
			if err != nil || !nullFields {
				t.Fatalf("legacy-shaped message did not store SQL NULLs: %v", err)
			}

			index := 0
			start := answerRequest{SlotID: "start", MessageID: offer.IdExternal, ChoiceIndex: &index}
			end := answerRequest{SlotID: "destination", MessageID: offer.IdExternal, ChoiceIndex: &index}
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
			send(messageRequest{MessageText: "duplicate approval", EndpointAnswers: []answerRequest{start, start}})
			readEvent(t, conn, "error")
			send(messageRequest{MessageText: "fail approval", EndpointAnswers: []answerRequest{start}})
			readEvent(t, conn, "error")

			request := messageRequest{MessageText: "approve"}
			wantMessages := 4
			switch scenario {
			case "single match retained":
				request.EndpointAnswers = []answerRequest{start}
			case "partial approval":
				request.EndpointAnswers = []answerRequest{end}
				send(request)
				user := readEvent(t, conn, "user_message").Message
				assistant := readEvent(t, conn, "assistant_message").Message
				if len(user.EndpointAnswers) != 1 || user.EndpointAnswers[0].SlotID != "destination" || user.EndpointAnswers[0].Location != park || assistant.FlightRoute != nil {
					t.Fatalf("unexpected partial approval: %+v %+v", user, assistant)
				}
				reopened := dialChat(t, socketURL, client, testOrigin, 101)
				if transcript := readEvent(t, reopened, "history").History; len(transcript.Messages) != 4 ||
					len(transcript.Messages[1].EndpointChoices) != 2 || len(transcript.Messages[2].EndpointAnswers) != 1 {
					t.Fatalf("pending offer and answer lost on reconnect: %+v", transcript)
				}
				request.EndpointAnswers = []answerRequest{start}
				wantMessages += 2
			case "both ambiguous":
				request.EndpointAnswers = []answerRequest{start, end}
			}
			send(request)
			user := readEvent(t, conn, "user_message").Message
			preview := readEvent(t, conn, "assistant_message").Message
			if len(user.EndpointAnswers) < 1 || user.EndpointAnswers[0].Location != theatre || user.EndpointAnswers[0].MessageID != offer.IdExternal ||
				preview.FlightRoute == nil || !slices.Equal(preview.FlightRoute.Geometry.Coordinates, [][2]float64{{3.38, 6.52}, {3.4, 6.45}}) {
				t.Fatalf("unexpected approval or route: %+v %+v", user, preview)
			}
			if !strings.HasPrefix(preview.MessageText, "**Direct preview only because full route checks are incomplete.**\n\n") {
				t.Fatalf("route reply is missing its bold verdict: %q", preview.MessageText)
			}
			if scenario == "both ambiguous" && (len(user.EndpointAnswers) != 2 || user.EndpointAnswers[1].Location != park) {
				t.Fatalf("destination approval missing: %+v", user)
			}
			send(request)
			readEvent(t, conn, "error")

			reconnected := dialChat(t, socketURL, client, testOrigin, 101)
			saved := readEvent(t, reconnected, "history").History.Messages
			if len(saved) != wantMessages || !reflect.DeepEqual(saved[len(saved)-1].FlightRoute, preview.FlightRoute) ||
				saved[len(saved)-1].MessageText != preview.MessageText ||
				!slices.Equal(saved[len(saved)-2].EndpointAnswers, user.EndpointAnswers) || saved[1].EndpointChoices[0].Choices[0] != theatre {
				t.Fatalf("unexpected replay: %+v", saved)
			}
			var stored model.Message
			if err := db.Where("id_external = ?", offer.IdExternal).First(&stored).Error; err != nil ||
				stored.RouteMetadata == nil || stored.RouteMetadata.Updates[0].Query != "Theatre" {
				t.Fatalf("endpoint metadata did not round trip: %+v, %v", stored.RouteMetadata, err)
			}
			if scenario == "single match retained" && (stored.RouteMetadata.Updates[1].Resolved == nil || *stored.RouteMetadata.Updates[1].Resolved != park) {
				t.Fatal("the unambiguous endpoint was lost")
			}

			sendTestMessage(t, conn, "replace start")
			readEvent(t, conn, "user_message")
			newOffer := readEvent(t, conn, "assistant_message").Message
			send(messageRequest{MessageText: "approve stale", EndpointAnswers: []answerRequest{start}})
			readEvent(t, conn, "error")
			send(messageRequest{MessageText: "approve new", EndpointAnswers: []answerRequest{{SlotID: "start", MessageID: newOffer.IdExternal, ChoiceIndex: &index}}})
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

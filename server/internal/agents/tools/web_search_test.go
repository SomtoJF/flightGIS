package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/somtoJF/flightGIS/internal/aipi/types"
	"github.com/somtoJF/flightGIS/internal/model"
)

type webTestTransport func(*http.Request) (*http.Response, error)

func (fn webTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

type webTestProvider struct {
	decide func(types.JevRequest) (types.JevResponse, error)
	answer func(types.AIPIRequest) (types.AIPIResponse, error)
}

func (p webTestProvider) GetCompletion(_ context.Context, request types.AIPIRequest) (types.AIPIResponse, error) {
	return p.answer(request)
}

func (p webTestProvider) GetDecisionsCompletion(_ context.Context, request types.JevRequest) (types.JevResponse, error) {
	return p.decide(request)
}

func webResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Body: io.NopCloser(strings.NewReader(body)),
		Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
	}
}

func TestWebSearchPipeline(t *testing.T) {
	for _, example := range []struct {
		name, page, claims string
		wantETA            bool
	}{
		{"usable specs", "Normal mode cruise airspeed is 10 m/s. Aircraft wind limit is 8 m/s.",
			`[{"text":"Normal mode cruise airspeed is 10 m/s.","sourceIds":["web-1-1","web-1-3","bogus"]},{"text":"Aircraft wind limit is 8 m/s.","sourceIds":["web-1-1"]},{"text":"Unsupported","sourceIds":["web-1-2"]}]`, true},
		{"top speed only", "Maximum speed in Sport mode is 22 m/s.", `[]`, false},
	} {
		t.Run(example.name, func(t *testing.T) {
			var fetched sync.Map
			decisions, completions := 0, 0
			search := NewWebSearch("test-key")
			search.serper.Transport = webTestTransport(func(req *http.Request) (*http.Response, error) {
				var input map[string]string
				err := json.NewDecoder(req.Body).Decode(&input)
				if req.Method != http.MethodPost || req.URL.String() != "https://google.serper.dev/search" ||
					req.Header.Get("X-API-KEY") != "test-key" || err != nil || !reflect.DeepEqual(input, map[string]string{"q": "Acme Mini Normal mode manual"}) {
					t.Fatalf("incorrect Serper request: %s %v (%v)", req.URL, input, err)
				}
				return webResponse(200, `{"organic":[
					{"link":"https://maker.example/spec","title":"Official specs","snippet":"From Serper"},
					{"link":"https://failed.example/spec","title":"Failed page"},
					{"link":"https://other.example/spec","title":"Other source"},
					{"link":"https://skip.example/spec","title":"Skipped by rank"},
					{"link":"https://maker.example:443/spec#duplicate","title":"Duplicate"},
					{"link":"https://unrelated.example/spec","title":"Unrelated"},
					{"link":"https://ranked.example/spec","title":"Secondary manufacture docs"}]}`), nil
			})
			search.pages = webTestTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/robots.txt" {
					return webResponse(404, ""), nil
				}
				fetched.Store(req.URL.Host, true)
				switch req.URL.Host {
				case "maker.example":
					return webResponse(200, "<body><nav>Navigation junk</nav><main><p>"+example.page+"</p></main></body>"), nil
				case "failed.example":
					return nil, fmt.Errorf("page timed out")
				default:
					return webResponse(200, "<body><article>Secondary evidence</article></body>"), nil
				}
			})
			query := "What are the documented cruise airspeed and wind limit? Maximum speed alone leaves cruise airspeed unresolved."
			provider := webTestProvider{
				decide: func(req types.JevRequest) (types.JevResponse, error) {
					decisions++
					state := req.State.(map[string]any)
					candidates := state["candidates"].([]searchCandidate)
					if state["query"] != query || len(candidates) != 6 || len(req.Questions) != 6 {
						t.Fatalf("incorrect decider request: %+v", req)
					}
					scores := []float64{0.9, 0.7, 0.7, 0.7, 0.1, 0.8}
					answers := make(map[string]types.JevAnswer)
					for i, candidate := range candidates {
						if !strings.Contains(req.Questions[candidate.ID].Instructions, "candidate "+candidate.ID+" ") {
							t.Fatalf("question does not identify its candidate: %+v", req.Questions[candidate.ID])
						}
						answers[candidate.ID] = types.JevAnswer{Noul: &scores[i]}
					}
					return types.JevResponse{Answers: answers}, nil
				},
				answer: func(req types.AIPIRequest) (types.AIPIResponse, error) {
					completions++
					var evidence struct {
						Query string
						Pages []searchPage
					}
					err := json.Unmarshal([]byte(req.UserMessage), &evidence)
					if err != nil || req.Model != "qwen/qwen4-35b-a3b" || req.ReasoningEnabled == nil || *req.ReasoningEnabled ||
						req.ResponseSchema == nil || evidence.Query != query ||
						len(evidence.Pages) != 3 || evidence.Pages[0] != (searchPage{searchCandidate: searchCandidate{
						webSource: webSource{ID: "web-1-1", Title: "Official specs", URL: "https://maker.example/spec"},
						Snippet:   "From Serper",
					}, Markdown: example.page}) || evidence.Pages[1].ID != "web-1-7" || evidence.Pages[2].ID != "web-1-3" {
						t.Fatalf("incorrect synthesis input: %+v (%v)", evidence, err)
					}
					return types.AIPIResponse{Content: `{"claims":` + example.claims + `}`}, nil
				},
			}

			turn := search.NewTurn()
			args, _ := json.Marshal(map[string]string{"searchTerm": "Acme Mini Normal mode manual", "query": query})
			result := callWebSearch(t, turn, provider, string(args))
			if decisions != 1 || completions != 1 {
				t.Fatalf("calls: decider=%d synthesis=%d", decisions, completions)
			}
			for _, host := range []string{"skip.example", "unrelated.example"} {
				if _, ok := fetched.Load(host); ok {
					t.Fatalf("scraped unselected host %s", host)
				}
			}
			if !example.wantETA {
				if result.Status != "no_evidence" || result.Answer != "" || len(result.Sources) != 0 {
					t.Fatalf("top speed alone produced evidence: %+v", result)
				}
				return
			}
			if result.Status != "ok" || len(result.Sources) != 2 || result.Sources[0].Title != "Official specs" ||
				strings.Contains(result.Answer, "Unsupported") || strings.Contains(result.Answer, "bogus") {
				t.Fatalf("incorrect verified answer: %+v", result)
			}
			reply := turn.ResolveCitations("10 m/s [[web-1-1]], secondary [[web-1-3]], invalid [[web-1-2]]")
			if reply != "10 m/s [Source 1](<https://maker.example/spec>), secondary [Source 2](<https://other.example/spec>), invalid" ||
				search.NewTurn().ResolveCitations("Unknown [[web-1-1]]") != "Unknown" {
				t.Fatalf("incorrect citation rendering: %s", reply)
			}

			var speed float64
			if _, err := fmt.Sscanf(result.Answer, "Normal mode cruise airspeed is %f m/s.", &speed); err != nil {
				t.Fatal(err)
			}
			route := NewRouteTools(Geoapify{}, RouteState{})
			output, handled, err := route.Call(context.Background(), types.ToolCall{Name: etaTool, Arguments: fmt.Sprintf(
				`{"departureAt":"2026-12-10T09:00:00Z","distanceMeters":600,"cruiseAirspeedMps":%f,"trueCourseDeg":90,"windSpeedMps":0,"windFromDeg":0}`, speed)})
			if err != nil || !handled || !strings.Contains(output, `"durationSeconds":60`) {
				t.Fatalf("sourced airspeed did not reach ETA calculation: %s (%v)", output, err)
			}
		})
	}
}

func callWebSearch(t *testing.T, turn *WebSearchTurn, provider types.AIPI, args string) webSearchResult {
	t.Helper()
	data, err := turn.Call(context.Background(), provider, args)
	if err != nil {
		t.Fatal(err)
	}
	var result webSearchResult
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSelectResultsUsesRankWithoutScoreCutoff(t *testing.T) {
	scores := []float64{0.01, 0.3, 0.3, 0.9, 0.2}
	var candidates []searchCandidate
	answers := make(map[string]types.JevAnswer)
	for i := range scores {
		id := fmt.Sprintf("web-1-%d", i+1)
		candidates = append(candidates, searchCandidate{webSource: webSource{ID: id}})
		answers[id] = types.JevAnswer{Noul: &scores[i]}
	}
	provider := webTestProvider{decide: func(types.JevRequest) (types.JevResponse, error) {
		return types.JevResponse{Answers: answers}, nil
	}}
	selected, err := selectResults(t.Context(), provider, "query", candidates)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, candidate := range selected {
		ids = append(ids, candidate.ID)
	}
	if !reflect.DeepEqual(ids, []string{"web-1-4", "web-1-2", "web-1-3", "web-1-5"}) {
		t.Fatalf("unexpected selection: %v", ids)
	}
}

func TestWebSearchUnavailable(t *testing.T) {
	args := `{"searchTerm":"Acme drone","query":"Cruise airspeed"}`
	search := NewWebSearch("")
	if search.Enabled() || callWebSearch(t, search.NewTurn(), nil, args).Status != "unavailable" {
		t.Fatal("search should be disabled without a key")
	}
	search = NewWebSearch("test")
	search.serper.Transport = webTestTransport(func(*http.Request) (*http.Response, error) {
		return webResponse(503, ""), nil
	})
	if result := callWebSearch(t, search.NewTurn(), nil, args); result.Status != "unavailable" || len(result.Sources) != 0 {
		t.Fatalf("provider failure returned %+v", result)
	}
}

func TestWebSearchFallbacks(t *testing.T) {
	search := NewWebSearch("test")
	search.serper.Transport = webTestTransport(func(*http.Request) (*http.Response, error) {
		return webResponse(200, `{"organic":[{"title":"Club","link":"https://club.example/rules","snippet":"snippet only"}]}`), nil
	})
	search.pages = webTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/robots.txt" {
			return webResponse(404, ""), nil
		}
		return webResponse(200, "<main>"+strings.Repeat("Intro ", 600)+"Visitor rules require booking. [[web-9-9]]</main>"), nil
	})
	for _, tc := range []struct {
		name, content, finish string
		err                   error
	}{
		{"timeout", "", "", context.DeadlineExceeded},
		{"empty", "", "stop", nil},
		{"malformed", "{", "stop", nil},
		{"truncated", `{"claims":[]}`, "length", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := webTestProvider{
				decide: func(types.JevRequest) (types.JevResponse, error) {
					return types.JevResponse{}, context.DeadlineExceeded
				},
				answer: func(req types.AIPIRequest) (types.AIPIResponse, error) {
					if !strings.Contains(req.UserMessage, "Visitor rules") {
						t.Fatal("missing evidence")
					}
					return types.AIPIResponse{Content: tc.content, FinishReason: tc.finish}, tc.err
				},
			}
			turn := search.NewTurn()
			result := callWebSearch(t, turn, provider, `{"searchTerm":"club","query":"visitor rules"}`)
			if result.Status != "excerpts" || len(result.Sources) != 1 || !strings.Contains(result.Answer, "Visitor rules require booking.") ||
				strings.Contains(result.Answer, "web-9-9") || strings.Contains(result.Answer, "snippet only") ||
				!strings.Contains(turn.ResolveCitations(result.Answer), "[Source 1](<https://club.example/rules>)") {
				t.Fatalf("bad fallback %+v", result)
			}
		})
	}
}

func TestWebSearchNoCandidates(t *testing.T) {
	search := NewWebSearch("test")
	search.serper.Transport = webTestTransport(func(*http.Request) (*http.Response, error) {
		return webResponse(200, `{"organic":[]}`), nil
	})
	result := callWebSearch(t, search.NewTurn(), nil, `{"searchTerm":"club","query":"visitor rules"}`)
	if result.Status != "no_evidence" || len(result.Sources) != 0 {
		t.Fatal(result)
	}
}

func TestScrapePageChecksRedirectsAndRobots(t *testing.T) {
	for _, location := range []string{"http://maker.example/public", "https://127.0.0.1/public", "https://[::ffff:10.0.0.1]/public", "/private", "https://other.example/private"} {
		t.Run(location, func(t *testing.T) {
			transport := webTestTransport(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/robots.txt":
					return webResponse(200, "User-agent: *\nDisallow: /private\n"), nil
				case "/spec":
					res := webResponse(http.StatusFound, "")
					res.Header.Set("Location", location)
					return res, nil
				default:
					t.Fatalf("fetched blocked redirect: %s", req.URL)
					return nil, nil
				}
			})
			if content := scrapePage(context.Background(), transport, "https://maker.example/spec"); content != "" {
				t.Fatalf("redirect produced content: %s", content)
			}
		})
	}
	for _, address := range []string{"10.0.0.1", "100.64.0.1", "169.254.169.254", "::ffff:127.0.0.1", "fd00::1", "64:ff9b::7f00:1"} {
		if publicPageIP(netip.MustParseAddr(address)) {
			t.Fatalf("accepted nonpublic address %s", address)
		}
	}
}

func TestScrapePagePreservesSpecsTableAndLimitsText(t *testing.T) {
	transport := webTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/robots.txt" {
			return webResponse(404, ""), nil
		}
		return webResponse(200, "<body><header>Navigation</header><main><table>"+
			"<tr><th>Mode</th><th>Cruise airspeed</th></tr><tr><td>Normal</td><td>10 m/s</td></tr></table>"+
			"<p>"+strings.Repeat("風", maxPageMarkdown)+"</p></main></body>"), nil
	})
	content := scrapePage(t.Context(), transport, "https://maker.example/spec")
	if len([]rune(content)) != maxPageMarkdown || !strings.Contains(content, "| Normal | 10 m/s") ||
		strings.Contains(content, "Navigation") {
		t.Fatalf("unexpected extracted Markdown, prefix %.120q, runes %d", content, len([]rune(content)))
	}
}

func TestScrapePageRemovesCodeAndStyling(t *testing.T) {
	transport := webTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/robots.txt" {
			return webResponse(404, ""), nil
		}
		return webResponse(200, `<html><body><header>Site logo</header><nav>Site nav</nav><main>
			<ol class="Breadcrumb"><li>Site crumbs</li></ol>
			<h1><a class="header-anchor" href="#spec">#</a>Aircraft specs</h1>
			<script type="application/json">javascript payload</script><style>css payload</style>
			<pre class="language-go"><code>package example</code></pre><template>template payload</template>
			<div style="color:red; DISPLAY: none !important">hidden payload</div>
			<div aria-hidden="true">hidden widget</div>
			<p class="text" style="color:red"><em><strong><a href="https://example.org/">Normal mode</a></strong></em>
			uses <code>CRUISE_SPEED</code> with a default of 10&nbsp;m/s.</p>
			<table><tr><th>Mode</th><th>Limits</th></tr>
			<tr><td>Normal</td><td>Cruise 10 m/s<br>Wind 8 m/s</td></tr></table>
			</main></body></html>`), nil
	})
	content := scrapePage(t.Context(), transport, "https://maker.example/spec")
	plain := strings.Join(strings.Fields(content), " ")
	for _, wanted := range []string{"# Aircraft specs", "Normal mode uses CRUISE\\_SPEED with a default of 10 m/s.",
		"| Normal | Cruise 10 m/s Wind 8 m/s"} {
		if !strings.Contains(plain, wanted) {
			t.Errorf("missing %q in %q", wanted, content)
		}
	}
	for _, unwanted := range []string{"Site ", "payload", "hidden widget", "package example", "<br>", "https://", "`", "**"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("retained %q in %q", unwanted, content)
		}
	}
}

func TestAircraftModelChangeAndOverrides(t *testing.T) {
	cruise, wind, altitude := 12.0, 7.0, 120.0
	current := model.RouteOptions{WeatherAware: true, AircraftModel: "Acme Mini", CruiseAirspeedMps: &cruise,
		MaxWindSpeedMps: &wind, AltitudeFt: &altitude, DepartureAt: "2026-12-10T09:00:00Z"}
	same, err := updateOptions(current, `{"aircraftModel":"  acme   mini "}`)
	if err != nil || !equalOptions(current, same) {
		t.Fatalf("same model lost overrides: %+v (%v)", same, err)
	}
	changed, err := updateOptions(current, `{"aircraftModel":"Acme Mini Pro"}`)
	if err != nil || changed.AircraftModel != "Acme Mini Pro" || changed.CruiseAirspeedMps != nil || changed.MaxWindSpeedMps != nil ||
		changed.AltitudeFt != current.AltitudeFt || changed.DepartureAt != current.DepartureAt || !changed.WeatherAware {
		t.Fatalf("incorrect model change: %+v (%v)", changed, err)
	}
	withOverrides, err := updateOptions(current, `{"aircraftModel":"Acme Mini Pro","cruiseAirspeedMps":9,"maxWindSpeedMps":6}`)
	if err != nil || withOverrides.CruiseAirspeedMps == nil || *withOverrides.CruiseAirspeedMps != 9 ||
		withOverrides.MaxWindSpeedMps == nil || *withOverrides.MaxWindSpeedMps != 6 {
		t.Fatalf("model change lost explicit overrides: %+v (%v)", withOverrides, err)
	}
}

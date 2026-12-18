package learningpath

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeremi777/language-prioritizer/internal/auth"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

type fakeStore struct {
	err   error
	calls []string
}

func (f *fakeStore) record(call string) error { f.calls = append(f.calls, call); return f.err }

func (f *fakeStore) CreatePath(_ context.Context, learnerID string, input NewPath) (Path, error) {
	return Path{ID: idA, LanguageCode: input.LanguageCode, Title: input.Title}, f.record("CreatePath " + learnerID + " " + input.LanguageCode)
}

func (f *fakeStore) Paths(_ context.Context, learnerID, languageCode string) ([]Path, error) {
	return []Path{}, f.record("Paths " + learnerID + " " + languageCode)
}

func (f *fakeStore) Path(_ context.Context, learnerID, id string) (Path, error) {
	return Path{ID: id, LanguageCode: "ja-JP", Title: "Genki"}, f.record("Path " + learnerID + " " + id)
}

func (f *fakeStore) UpdatePath(_ context.Context, learnerID, id string, change PathChange) (Path, error) {
	return Path{ID: id, LanguageCode: "ja-JP", Title: *change.Title.Value}, f.record("UpdatePath " + learnerID + " " + id)
}

func (f *fakeStore) AddNode(_ context.Context, learnerID, pathID string, input NewNode) (Node, error) {
	return Node{ID: idB, PathID: pathID, Type: input.Type, Title: input.Title, Position: 1, SkillTags: []string{}, PrerequisiteIDs: []string{}, Eligible: true}, f.record("AddNode " + learnerID + " " + pathID)
}

func (f *fakeStore) Nodes(_ context.Context, learnerID, pathID string) ([]Node, error) {
	return []Node{}, f.record("Nodes " + learnerID + " " + pathID)
}

func (f *fakeStore) Node(_ context.Context, learnerID, id string) (Node, error) {
	return Node{ID: id, Type: Lesson, Title: "L", SkillTags: []string{}, PrerequisiteIDs: []string{}}, f.record("Node " + learnerID + " " + id)
}

func (f *fakeStore) UpdateNode(_ context.Context, learnerID, id string, _ NodeChange) (Node, error) {
	return Node{ID: id, Type: Lesson, Title: "L", SkillTags: []string{}, PrerequisiteIDs: []string{}}, f.record("UpdateNode " + learnerID + " " + id)
}

func (f *fakeStore) AddPrerequisite(_ context.Context, learnerID, nodeID, prerequisiteID string) (Node, error) {
	return Node{ID: nodeID, Type: Lesson, Title: "L", SkillTags: []string{}, PrerequisiteIDs: []string{prerequisiteID}}, f.record("AddPrerequisite " + learnerID + " " + nodeID + " " + prerequisiteID)
}

func (f *fakeStore) RemovePrerequisite(_ context.Context, learnerID, nodeID, prerequisiteID string) error {
	return f.record("RemovePrerequisite " + learnerID + " " + nodeID + " " + prerequisiteID)
}

func (f *fakeStore) SetCompletion(_ context.Context, learnerID, nodeID string, completed bool) (Node, error) {
	call := "Reopen "
	if completed {
		call = "Complete "
	}
	return Node{ID: nodeID, Type: Lesson, Title: "L", SkillTags: []string{}, PrerequisiteIDs: []string{}}, f.record(call + learnerID + " " + nodeID)
}

func (f *fakeStore) EligibleActivities(_ context.Context, learnerID, languageCode string) ([]Node, error) {
	return []Node{}, f.record("EligibleActivities " + learnerID + " " + languageCode)
}

func guardStub(next func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-test-learner") == "" {
			httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Valid bearer token and x-session-hash are required.")
			return
		}
		next(w, r, auth.User{LearnerID: r.Header.Get("x-test-learner")})
	}
}

func serve(store *fakeStore, method, path, body string, authenticated bool) *httptest.ResponseRecorder {
	h := httpx.Handler(nil, nil, NewHandler(store, guardStub).Register)
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if authenticated {
		r.Header.Set("x-test-learner", "l1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestRoutes(t *testing.T) {
	const node = `{"id":"` + idB + `","path_id":"","parent_id":null,"node_type":"lesson","title":"L","description":null,"position":0,"source_title":null,"source_url":null,"notes":null,"skill_tags":[],"optional":false,"repeatable":false,"archived":false,"completed_at":null,"prerequisite_ids":[],"eligible":false}`
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
		want, call               string
	}{
		{"create path", "POST", "/api/v1/learning-paths", `{"language_code":"ja-JP","title":"Genki"}`, 201, `{"id":"` + idA + `","language_code":"ja-JP","title":"Genki","description":null,"archived":false}`, "CreatePath l1 ja-JP"},
		{"list paths", "GET", "/api/v1/learning-paths", "", 200, `[]`, "Paths l1 "},
		{"list paths by language", "GET", "/api/v1/learning-paths?language_code=nl-NL", "", 200, `[]`, "Paths l1 nl-NL"},
		{"get path", "GET", "/api/v1/learning-paths/" + idA, "", 200, `"title":"Genki"`, "Path l1 " + idA},
		{"update path", "PATCH", "/api/v1/learning-paths/" + idA, `{"title":"Minna"}`, 200, `"title":"Minna"`, "UpdatePath l1 " + idA},
		{"add node", "POST", "/api/v1/learning-paths/" + idA + "/nodes", `{"node_type":"unit","title":"Unit 1"}`, 201, `"node_type":"unit"`, "AddNode l1 " + idA},
		{"list nodes", "GET", "/api/v1/learning-paths/" + idA + "/nodes", "", 200, `[]`, "Nodes l1 " + idA},
		{"get node", "GET", "/api/v1/learning-nodes/" + idB, "", 200, `"id":"` + idB + `"`, "Node l1 " + idB},
		{"update node", "PATCH", "/api/v1/learning-nodes/" + idB, `{"title":"New"}`, 200, `"id":"` + idB + `"`, "UpdateNode l1 " + idB},
		{"add prerequisite", "POST", "/api/v1/learning-nodes/" + idB + "/prerequisites", `{"prerequisite_id":"` + idA + `"}`, 200, `"prerequisite_ids":["` + idA + `"]`, "AddPrerequisite l1 " + idB + " " + idA},
		{"remove prerequisite", "DELETE", "/api/v1/learning-nodes/" + idB + "/prerequisites/" + idA, "", 204, ``, "RemovePrerequisite l1 " + idB + " " + idA},
		{"complete", "PUT", "/api/v1/learning-nodes/" + idB + "/completion", "", 200, `"id":"` + idB + `"`, "Complete l1 " + idB},
		{"reopen", "DELETE", "/api/v1/learning-nodes/" + idB + "/completion", "", 200, `"id":"` + idB + `"`, "Reopen l1 " + idB},
		{"eligible activities", "GET", "/api/v1/learner/languages/ja-JP/eligible-activities", "", 200, `[]`, "EligibleActivities l1 ja-JP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			w := serve(store, tc.method, tc.path, tc.body, true)
			body := strings.TrimSpace(w.Body.String())
			if w.Code != tc.status || !strings.Contains(body, tc.want) || len(store.calls) != 1 || store.calls[0] != tc.call {
				t.Fatalf("status=%d body=%s calls=%v", w.Code, body, store.calls)
			}
		})
	}
	store := &fakeStore{}
	if w := serve(store, "GET", "/api/v1/learning-nodes/"+idB, "", true); strings.TrimSpace(w.Body.String()) != node {
		t.Fatalf("node body = %s", w.Body.String())
	}
}

func TestErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"not found", ErrNotFound, 404, `"NOT_FOUND"`},
		{"cycle", ErrCycle, 409, `"PREREQUISITE_CYCLE"`},
		{"selected path", ErrPathSelected, 409, `"PATH_SELECTED"`},
		{"validation", httpx.Invalid(httpx.NewFieldError("title", "Must be 1 to 200 characters.")), 422, `"details":{"fields":[{"field":"title","message":"Must be 1 to 200 characters."}]}`},
		{"unexpected", errors.New("connection refused"), 500, `"INTERNAL_ERROR"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := serve(&fakeStore{err: tc.err}, "PUT", "/api/v1/learning-nodes/"+idB+"/completion", "", true)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) || strings.Contains(w.Body.String(), "connection refused") {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestMalformedInputNeverReachesTheStore(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
		want                     string
	}{
		{"path id", "GET", "/api/v1/learning-paths/not-a-uuid", "", 404, `"NOT_FOUND"`},
		{"uppercase path id", "GET", "/api/v1/learning-paths/" + strings.ToUpper(idA), "", 404, `"NOT_FOUND"`},
		{"uppercase node id", "PUT", "/api/v1/learning-nodes/" + strings.ToUpper(idB) + "/completion", "", 404, `"NOT_FOUND"`},
		{"uppercase prerequisite body id", "POST", "/api/v1/learning-nodes/" + idB + "/prerequisites", `{"prerequisite_id":"` + strings.ToUpper(idA) + `"}`, 422, `"field":"prerequisite_id"`},
		{"path id on patch", "PATCH", "/api/v1/learning-paths/1", `{"title":"x"}`, 404, `"NOT_FOUND"`},
		{"node list id", "GET", "/api/v1/learning-paths/x/nodes", "", 404, `"NOT_FOUND"`},
		{"node id", "GET", "/api/v1/learning-nodes/x", "", 404, `"NOT_FOUND"`},
		{"completion id", "PUT", "/api/v1/learning-nodes/x/completion", "", 404, `"NOT_FOUND"`},
		{"prerequisite path id", "DELETE", "/api/v1/learning-nodes/" + idB + "/prerequisites/x", "", 404, `"NOT_FOUND"`},
		{"prerequisite body id", "POST", "/api/v1/learning-nodes/" + idB + "/prerequisites", `{"prerequisite_id":"x"}`, 422, `"field":"prerequisite_id"`},
		{"missing prerequisite body", "POST", "/api/v1/learning-nodes/" + idB + "/prerequisites", `{}`, 422, `"field":"prerequisite_id"`},
		{"unknown field", "POST", "/api/v1/learning-paths", `{"language_code":"ja-JP","title":"x","learner_id":"l2"}`, 400, `"MALFORMED_JSON"`},
		{"node duration", "POST", "/api/v1/learning-paths/" + idA + "/nodes", `{"node_type":"lesson","title":"L","estimated_minutes":30}`, 400, `"MALFORMED_JSON"`},
		{"unknown node field", "PATCH", "/api/v1/learning-nodes/" + idB, `{"path_id":"x"}`, 400, `"MALFORMED_JSON"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			w := serve(store, tc.method, tc.path, tc.body, true)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) || len(store.calls) != 0 {
				t.Fatalf("status=%d body=%s calls=%v", w.Code, w.Body.String(), store.calls)
			}
		})
	}
}

func TestRoutesRequireAuthenticationAndAllowedMethods(t *testing.T) {
	routes := [][2]string{
		{"POST", "/api/v1/learning-paths"}, {"GET", "/api/v1/learning-paths"}, {"GET", "/api/v1/learning-paths/" + idA}, {"PATCH", "/api/v1/learning-paths/" + idA},
		{"POST", "/api/v1/learning-paths/" + idA + "/nodes"}, {"GET", "/api/v1/learning-paths/" + idA + "/nodes"},
		{"GET", "/api/v1/learning-nodes/" + idB}, {"PATCH", "/api/v1/learning-nodes/" + idB},
		{"POST", "/api/v1/learning-nodes/" + idB + "/prerequisites"}, {"DELETE", "/api/v1/learning-nodes/" + idB + "/prerequisites/" + idA},
		{"PUT", "/api/v1/learning-nodes/" + idB + "/completion"}, {"DELETE", "/api/v1/learning-nodes/" + idB + "/completion"},
		{"GET", "/api/v1/learner/languages/ja-JP/eligible-activities"},
	}
	store := &fakeStore{}
	for _, route := range routes {
		if w := serve(store, route[0], route[1], `{}`, false); w.Code != 401 {
			t.Errorf("%s %s status=%d", route[0], route[1], w.Code)
		}
	}
	if len(store.calls) != 0 {
		t.Fatalf("store reached without authentication: %v", store.calls)
	}
	if w := serve(store, "POST", "/api/v1/learning-nodes/"+idB+"/completion", "", true); w.Code != 405 || w.Header().Get("Allow") != "PUT, DELETE" {
		t.Fatalf("status=%d allow=%q", w.Code, w.Header().Get("Allow"))
	}
}

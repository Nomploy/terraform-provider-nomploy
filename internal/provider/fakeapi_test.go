package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeAPI is an in-memory stand-in for the nomploy panel's REST API, with the
// same quirks the provider has to respect: tRPC-style paths, x-api-key auth,
// JSON null rejected on create/update, and a random suffix appended to appName.
type fakeAPI struct {
	t      *testing.T
	mu     sync.Mutex
	seq    int
	rows   map[string]map[string]any // "<router>/<id>" → row
	calls  []string                  // "<router>.<procedure>" in order
	bodies map[string][]map[string]any
	server *httptest.Server
}

const fakeAPIKey = "test-key"

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{t: t, rows: map[string]map[string]any{}, bodies: map[string][]map[string]any{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAPI) count(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == call {
			n++
		}
	}
	return n
}

func (f *fakeAPI) lastBody(call string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	b := f.bodies[call]
	if len(b) == 0 {
		return nil
	}
	return b[len(b)-1]
}

func (f *fakeAPI) allBodies(call string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.bodies[call]...)
}

// row returns a stored row for a router (use it where a test creates just one).
func (f *fakeAPI) row(router string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, v := range f.rows {
		if strings.HasPrefix(k, router+"/") {
			return v
		}
	}
	return nil
}

func (f *fakeAPI) deleteAll(router string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.rows {
		if strings.HasPrefix(k, router+"/") {
			delete(f.rows, k)
		}
	}
}

func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"message": msg})
}

func ok(w http.ResponseWriter, v any) {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("x-api-key") != fakeAPIKey {
		fail(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	call := strings.TrimPrefix(r.URL.Path, "/api/")
	router, proc, found := strings.Cut(call, ".")
	if !found {
		fail(w, http.StatusNotFound, "no such procedure")
		return
	}
	idKey := router + "Id"

	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)

	if proc == "one" {
		if r.Method != http.MethodGet {
			fail(w, http.StatusMethodNotAllowed, "queries are GET")
			return
		}
		row, exists := f.rows[router+"/"+r.URL.Query().Get(idKey)]
		if !exists {
			fail(w, http.StatusNotFound, router+" not found")
			return
		}
		ok(w, row)
		return
	}

	if r.Method != http.MethodPost {
		fail(w, http.StatusMethodNotAllowed, "mutations are POST")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	f.bodies[call] = append(f.bodies[call], body)

	// The save* endpoints take required-present nullable fields; everything
	// else rejects null the way the panel's zod schemas do.
	if !strings.HasPrefix(proc, "save") {
		for k, v := range body {
			if v == nil {
				fail(w, http.StatusBadRequest, fmt.Sprintf("%s: expected string, received null", k))
				return
			}
		}
	}

	if proc == "create" {
		f.seq++
		id := fmt.Sprintf("%s-%d", router, f.seq)
		row := map[string]any{}
		for k, v := range body {
			row[k] = v
		}
		row[idKey] = id
		switch router {
		case "project":
			envID := fmt.Sprintf("env-%d", f.seq)
			row["environments"] = []any{
				map[string]any{"environmentId": envID + "-staging", "name": "staging", "isDefault": false},
				map[string]any{"environmentId": envID, "name": "production", "isDefault": true},
			}
			f.rows[router+"/"+id] = row
			ok(w, map[string]any{"project": row, "environment": map[string]any{"environmentId": envID}})
			return
		case "domain":
			// Panel column defaults.
			for k, v := range map[string]any{"port": 3000, "path": "/", "https": false, "certificateType": "none", "domainType": "application"} {
				if _, set := row[k]; !set {
					row[k] = v
				}
			}
		default:
			prefix, _ := body["appName"].(string)
			if prefix == "" {
				prefix = router
			}
			row["appName"] = prefix + "-abc123"
			if router == "application" {
				row["sourceType"] = "github"
				row["buildType"] = "nixpacks"
				row["customGitBuildPath"] = "/"
			}
			if _, set := row["dockerImage"]; !set && router != "application" && router != "compose" {
				row["dockerImage"] = router + ":default"
			}
		}
		f.rows[router+"/"+id] = row
		ok(w, row)
		return
	}

	id, _ := body[idKey].(string)
	row, exists := f.rows[router+"/"+id]
	if !exists {
		fail(w, http.StatusNotFound, router+" not found")
		return
	}

	switch proc {
	case "update", "saveDockerProvider", "saveGitProvider", "saveBuildType":
		for k, v := range body {
			row[k] = v
		}
		switch proc {
		case "saveDockerProvider":
			row["sourceType"] = "docker"
		case "saveGitProvider":
			row["sourceType"] = "git"
		}
		ok(w, row)
	case "remove", "delete":
		delete(f.rows, router+"/"+id)
		ok(w, true)
	case "deploy":
		ok(w, true)
	default:
		fail(w, http.StatusNotFound, "no such procedure")
	}
}

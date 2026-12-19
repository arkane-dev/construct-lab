package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// fakeOSF stands in for api.osf.io: two pages of schemas, the "OSF Preregistration" template's
// blocks as the live API served them (testdata), and draft creation as OSF's serializer checks it.
func fakeOSF(t *testing.T, token string) (*httptest.Server, *map[string]any) {
	blocks, err := os.ReadFile("testdata/osf_prereg_v4_blocks.json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			io.WriteString(w, `{"errors":[{"detail":"Authentication credentials were not provided."}]}`)
			return
		}
		schema := func(id, name string, v int) string {
			return `{"id":"` + id + `","type":"registration_schemas","attributes":{"name":"` + name + `","schema_version":` + string(rune('0'+v)) + `,"active":true}}`
		}
		switch {
		case r.URL.Path == "/schemas/registrations/" && r.URL.Query().Get("page") == "":
			io.WriteString(w, `{"data":[`+schema("old", "OSF Preregistration", 3)+`,`+schema("aspred", "Preregistration Template from AsPredicted.org", 4)+`],"links":{"next":"`+srv.URL+`/schemas/registrations/?page=2"}}`)
		case r.URL.Path == "/schemas/registrations/":
			io.WriteString(w, `{"data":[`+schema("v4", "OSF Preregistration", 4)+`],"links":{"next":null}}`)
		case r.URL.Path == "/schemas/registrations/v4/schema_blocks/":
			w.Write(blocks)
		case r.URL.Path == "/draft_registrations/" && r.Method == "POST":
			json.NewDecoder(r.Body).Decode(&got)
			data := got["data"].(map[string]any)
			attrs := data["attributes"].(map[string]any)
			if data["type"] != "draft_registrations" || attrs["acceptable_use_confirmed"] != true {
				w.WriteHeader(400)
				io.WriteString(w, `{"errors":[{"detail":"Confirm acceptable use by setting this field to true."}]}`)
				return
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"data":{"id":"abc12","type":"draft_registrations","links":{"html":"https://osf.io/registries/drafts/abc12/"}}}`)
		case r.URL.Path == "/draft_registrations/abc12/" && r.Method == "PATCH":
			io.WriteString(w, `{"data":{"id":"abc12"}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestSendPlanToOSF(t *testing.T) {
	srv, got := fakeOSF(t, "pat")
	old := osfAPI
	osfAPI = srv.URL
	defer func() { osfAPI = old }()

	a := testApp(t)
	pr, _ := a.CreateProject(t.TempDir(), "OSF test")
	a.SavePlan(pr.Path, readyPlan())
	if _, err := a.LockPlan(pr.Path, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SendPlanToOSF(pr.Path, "prereg-v1", true); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("no token: %v", err)
	}
	if _, err := a.SendPlanToOSF(pr.Path, "prereg-v1", false); err == nil || !strings.Contains(err.Error(), "acceptable use") {
		t.Errorf("no agreement: %v", err)
	}
	a.SaveOSFToken("wrong")
	if _, err := a.SendPlanToOSF(pr.Path, "prereg-v1", true); err == nil || !strings.Contains(err.Error(), "didn't accept the token") {
		t.Errorf("bad token: %v", err)
	}
	a.SaveOSFToken("pat")
	d, err := a.SendPlanToOSF(pr.Path, "prereg-v1", true)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "abc12" || d.Template != "OSF Preregistration, version 4" || d.URL == "" {
		t.Errorf("draft: %+v", d)
	}
	resp := (*got)["data"].(map[string]any)["attributes"].(map[string]any)["registration_responses"].(map[string]any)
	// Keys as the live template names them.
	for key, want := range map[string]string{
		"344-2":  "H1: Trust is higher with explanations.",
		"344-51": "139 participants per group.",
		"344-71": "Independent t-test (Welch), one-sided (greater), on trust by condition",
		"344-77": "Cohen's d = 0.3",
		"344-79": "attention check",
		"344-86": "Git tag: prereg-v1",
	} {
		if s, _ := resp[key].(string); !strings.Contains(s, want) {
			t.Errorf("%s = %q, want it to contain %q", key, s, want)
		}
	}
	// Choices and file inputs are left for OSF, and named.
	if _, ok := resp["344-4"]; ok {
		t.Error("filled the data-status choice, which is the researcher's to pick")
	}
	left := strings.Join(d.Left, " | ")
	for _, q := range []string{"Foreknowledge of data or evidence", "Study type", "Blinding of experimental treatments", "Transformations", "Indices"} {
		if !strings.Contains(left, q) {
			t.Errorf("left to do lacks %q: %s", q, left)
		}
	}
	st, _ := a.PlanState(pr.Path)
	if st.Locks[0].OSFURL != d.URL {
		t.Errorf("the lock doesn't record the draft: %+v", st.Locks[0])
	}
}

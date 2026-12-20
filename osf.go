package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
)

// Sending a locked plan to OSF as a draft registration.
//
// The draft stands alone, with no OSF project: OSF is moving projects to read-only, and drafts
// without one stay allowed. The app fills the text answers of the "OSF Preregistration"
// template from the plan. The choices (data status, study type, blinding) and the submission
// itself are the researcher's to make on OSF, where embargo and approval also happen.
//
// The template's question keys change with each version of it, so the app reads its questions
// when it sends, and matches answers to them by their labels.
//
// Checked against OSF's API source (CenterForOpenScience/osf.io, api/draft_registrations and
// api/nodes/serializers.py) and its live schema list, 2026-12-19. Tried with a real token on
// 2026-12-20: see osf_live_test.go.

// osfAPI is OSF's API root. Tests point it at a stand-in, and so does RC_OSF_API for trying
// the app against one.
var osfAPI = func() string {
	if u := os.Getenv("RC_OSF_API"); u != "" {
		return strings.TrimSuffix(u, "/")
	}
	return "https://api.osf.io/v2"
}()

const (
	osfHost     = "api.osf.io" // the key the token is saved under
	osfTemplate = "OSF Preregistration"
)

// OSFDraft is what sending gave back: the draft's id and its page on OSF.
type OSFDraft struct {
	ID       string   `json:"id"`
	URL      string   `json:"url"`
	Template string   `json:"template"` // name and version
	Filled   int      `json:"filled"`   // text answers filled
	Left     []string `json:"left"`     // required questions left for OSF
}

// OSFTokenSaved says whether an OSF token is saved.
func (a *App) OSFTokenSaved() bool { return a.osfToken() != "" }

func (a *App) osfToken() string {
	for _, t := range a.tokens() {
		if t.Host == osfHost {
			return t.Token
		}
	}
	return ""
}

// SaveOSFToken saves an OSF personal access token. An empty token removes it.
func (a *App) SaveOSFToken(token string) error {
	return a.saveToken(osfHost, "", token)
}

// SendPlanToOSF makes an OSF draft registration from a locked version of the plan. accept is
// the researcher's agreement to OSF's acceptable use terms, which OSF requires for a draft.
func (a *App) SendPlanToOSF(root, tag string, accept bool) (OSFDraft, error) {
	if !accept {
		return OSFDraft{}, errors.New("OSF asks you to agree to its acceptable use terms first")
	}
	tok := a.osfToken()
	if tok == "" {
		return OSFDraft{}, errors.New("save an OSF token first")
	}
	pr, err := readProject(root)
	if err != nil {
		return OSFDraft{}, err
	}
	repo, err := git.PlainOpen(pr.Path)
	if err != nil {
		return OSFDraft{}, err
	}
	p, err := planAt(repo, tag)
	if err != nil {
		return OSFDraft{}, fmt.Errorf("reading %s: %w", tag, err)
	}
	locks, err := readLocks(pr.Path)
	if err != nil {
		return OSFDraft{}, err
	}
	var l *Lock
	for i := range locks {
		if locks[i].Tag == tag {
			l = &locks[i]
		}
	}
	if l == nil {
		return OSFDraft{}, fmt.Errorf("no lock record for %s", tag)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := osfClient{token: tok}
	schema, err := c.template(ctx)
	if err != nil {
		return OSFDraft{}, err
	}
	qs, err := c.questions(ctx, schema.ID)
	if err != nil {
		return OSFDraft{}, err
	}
	answers := osfAnswers(p, *l)
	responses := map[string]string{}
	var left []string
	for _, q := range qs {
		if text, ok := answers[normLabel(q.Label)]; ok && q.Text && strings.TrimSpace(text) != "" {
			responses[q.Key] = text
		} else if q.Required {
			left = append(left, q.Label)
		}
	}
	d, err := c.createDraft(ctx, schema.ID, responses, fmt.Sprintf("%s (%s)", p.Study.Title, tag))
	if err != nil {
		return OSFDraft{}, err
	}
	d.Template = fmt.Sprintf("%s, version %d", schema.Name, schema.Version)
	d.Filled = len(responses)
	d.Left = left
	if d.Left == nil {
		d.Left = []string{}
	}
	s := readLockStatus(pr.Path)[tag]
	s.OSFDraft, s.OSFURL = d.ID, d.URL
	writeLockStatus(pr.Path, tag, s)
	return d, nil
}

// osfAnswers maps the template's question labels (normalised) to text from the plan.
// OSF stores answers HTML-escaped ("<" as "&lt;"), so the generated text says "below" and
// "above" instead of "<" and ">".
func osfAnswers(p Plan, l Lock) map[string]string {
	var hyp, models, criteria, measured, manipulated []string
	seenVar := map[string]bool{}
	for _, h := range p.Hypotheses {
		t, _ := testInfo(h.Test)
		hyp = append(hyp, fmt.Sprintf("%s: %s", h.ID, strings.TrimSpace(h.Statement)))
		on := h.Outcome
		if len(h.Predictors) > 0 {
			on += " by " + strings.Join(h.Predictors, ", ")
		}
		models = append(models, fmt.Sprintf("%s: %s, %s, on %s.", h.ID, testName(h.Test), sidedText(h.Sided), on))
		var c []string
		if h.Framework != "bayesian" {
			c = append(c, fmt.Sprintf("p below %g", h.Alpha))
		}
		if h.Framework != "frequentist" {
			c = append(c, fmt.Sprintf("a Bayes factor with a Cauchy prior of scale %g: evidence for the hypothesis at BF10 above %g, against it at BF10 below 1/%g", h.PriorScale, h.BFThreshold, h.BFThreshold))
		}
		criteria = append(criteria, fmt.Sprintf("%s: %s. Smallest effect size of interest: %s = %g.", h.ID, strings.Join(c, "; "), effectNames[t.Effect], h.SESOI))
		if !seenVar["o:"+h.Outcome] {
			seenVar["o:"+h.Outcome] = true
			measured = append(measured, h.Outcome)
		}
		for _, v := range h.Predictors {
			if !seenVar["p:"+v] {
				seenVar["p:"+v] = true
				manipulated = append(manipulated, v)
			}
		}
	}
	if len(p.Hypotheses) > 1 {
		criteria = append(criteria, "Correction across hypotheses: "+correctionName(p.Analysis.Correction)+".")
	}
	unit := p.Sample.Unit
	if unit == "" {
		unit = "units"
	}
	size := fmt.Sprintf("%d %s", p.Sample.N, unit)
	if p.Sample.PerGroup {
		size += " per group"
	}
	size += "."
	if p.Sample.MaxN > 0 {
		size += fmt.Sprintf(" At most %d.", p.Sample.MaxN)
	}
	other := []string{}
	if s := strings.TrimSpace(p.Exploratory); s != "" {
		other = append(other, "Exploratory: "+s)
	}
	if s := strings.TrimSpace(p.Analysis.Assumptions); s != "" {
		other = append(other, "If an assumption check fails: "+s)
	}
	prov := fmt.Sprintf("Written and locked with Construct Lab as version %d on %s. analysis/plan.toml SHA-256: %s. Git tag: %s.", l.Version, l.Time, l.Hash, l.Tag)
	if l.PushedTo != "" {
		prov += " The tag is on " + l.PushedTo + "."
	}
	prov += " Data at lock: " + dataSummary(l.Data) + "."
	if l.Reason != "" {
		prov += " Amendment: " + l.Reason
	}
	context := strings.TrimSpace(strings.TrimSpace(p.Other) + "\n\n" + prov)
	return map[string]string{
		"research questions or hypotheses":                                strings.TrimSpace(p.Study.Question + "\n\n" + strings.Join(hyp, "\n")),
		"explanation of foreknowledge and managing unintended influences": strings.TrimSpace(dataStatusText(p.Study.DataStatus) + " " + p.Study.DataNote),
		"study design":                       p.Study.Design,
		"sample size":                        size,
		"sample size rationale":              p.Sample.Rationale,
		"starting and stopping rules":        p.Sample.Stopping,
		"manipulated variables":              strings.Join(manipulated, ", "),
		"measured variables":                 strings.Join(measured, ", "),
		"statistical models":                 strings.Join(models, "\n"),
		"inference criteria":                 strings.Join(criteria, "\n"),
		"data inclusion and exclusion":       p.Analysis.Exclusions,
		"missing data":                       p.Analysis.Missing,
		"other planned analysis":             strings.Join(other, "\n\n"),
		"context and additional information": context,
	}
}

func normLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

type osfClient struct{ token string }

type osfSchema struct {
	ID      string
	Name    string
	Version int
}

type osfQuestion struct {
	Key, Label     string
	Text, Required bool
}

func (c osfClient) do(ctx context.Context, method, url string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	if strings.HasPrefix(url, "/") {
		url = osfAPI + url
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.api+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/vnd.api+json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach OSF: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == 401:
		return errors.New("OSF didn't accept the token. Make a new one at osf.io/settings/tokens with the osf.full_write scope")
	case resp.StatusCode == 403:
		return fmt.Errorf("OSF refused: %s. The token needs the osf.full_write scope", osfDetail(b))
	case resp.StatusCode == 429:
		return errors.New("OSF says too many requests. Try again in a minute")
	case resp.StatusCode >= 400:
		return fmt.Errorf("OSF answered %d: %s", resp.StatusCode, osfDetail(b))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// osfDetail is the first error detail in a JSON:API error body.
func osfDetail(b []byte) string {
	var e struct {
		Errors []struct {
			Detail any `json:"detail"`
		} `json:"errors"`
	}
	if json.Unmarshal(b, &e) == nil && len(e.Errors) > 0 {
		return strings.TrimSuffix(fmt.Sprint(e.Errors[0].Detail), ".")
	}
	return lastLine(strings.TrimSpace(string(b)))
}

// template finds the newest active "OSF Preregistration" schema.
func (c osfClient) template(ctx context.Context) (osfSchema, error) {
	var found []osfSchema
	url := "/schemas/registrations/?page%5Bsize%5D=100"
	for url != "" {
		var page struct {
			Data []struct {
				ID         string `json:"id"`
				Attributes struct {
					Name          string `json:"name"`
					SchemaVersion int    `json:"schema_version"`
					Active        bool   `json:"active"`
				} `json:"attributes"`
			} `json:"data"`
			Links struct {
				Next *string `json:"next"`
			} `json:"links"`
		}
		if err := c.do(ctx, "GET", url, nil, &page); err != nil {
			return osfSchema{}, err
		}
		for _, s := range page.Data {
			if s.Attributes.Name == osfTemplate && s.Attributes.Active {
				found = append(found, osfSchema{s.ID, s.Attributes.Name, s.Attributes.SchemaVersion})
			}
		}
		url = ""
		if page.Links.Next != nil {
			url = *page.Links.Next
		}
	}
	if len(found) == 0 {
		return osfSchema{}, fmt.Errorf("OSF has no active %q template any more", osfTemplate)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Version > found[j].Version })
	return found[0], nil
}

// questions lists a schema's inputs, each labelled by the question label before it.
func (c osfClient) questions(ctx context.Context, schemaID string) ([]osfQuestion, error) {
	var out []osfQuestion
	label := ""
	url := "/schemas/registrations/" + schemaID + "/schema_blocks/?page%5Bsize%5D=100"
	for url != "" {
		var page struct {
			Data []struct {
				Attributes struct {
					BlockType   string `json:"block_type"`
					DisplayText string `json:"display_text"`
					Key         string `json:"registration_response_key"`
					Required    bool   `json:"required"`
				} `json:"attributes"`
			} `json:"data"`
			Links struct {
				Next *string `json:"next"`
			} `json:"links"`
		}
		if err := c.do(ctx, "GET", url, nil, &page); err != nil {
			return nil, err
		}
		for _, b := range page.Data {
			a := b.Attributes
			switch {
			case a.BlockType == "question-label":
				label = strings.TrimSpace(a.DisplayText)
			case strings.HasSuffix(a.BlockType, "-input") && a.Key != "":
				text := a.BlockType == "long-text-input" || a.BlockType == "short-text-input"
				if a.BlockType != "file-input" {
					out = append(out, osfQuestion{Key: a.Key, Label: label, Text: text, Required: a.Required})
				}
			}
		}
		url = ""
		if page.Links.Next != nil {
			url = *page.Links.Next
		}
	}
	if len(out) == 0 {
		return nil, errors.New("OSF's template has no questions the app can read")
	}
	return out, nil
}

// createDraft makes a draft registration with no OSF project, then titles it.
func (c osfClient) createDraft(ctx context.Context, schemaID string, responses map[string]string, title string) (OSFDraft, error) {
	body := map[string]any{"data": map[string]any{
		"type": "draft_registrations",
		"attributes": map[string]any{
			"registration_responses":   responses,
			"acceptable_use_confirmed": true,
		},
		"relationships": map[string]any{
			"registration_schema": map[string]any{"data": map[string]string{"type": "registration_schemas", "id": schemaID}},
		},
	}}
	var resp struct {
		Data struct {
			ID    string `json:"id"`
			Links struct {
				HTML string `json:"html"`
			} `json:"links"`
		} `json:"data"`
	}
	if err := c.do(ctx, "POST", "/draft_registrations/", body, &resp); err != nil {
		return OSFDraft{}, err
	}
	d := OSFDraft{ID: resp.Data.ID, URL: resp.Data.Links.HTML}
	if d.URL == "" {
		d.URL = "https://osf.io/registries/drafts/" + d.ID + "/"
	}
	patch := map[string]any{"data": map[string]any{"type": "draft_registrations", "id": d.ID, "attributes": map[string]any{"title": title}}}
	// A failed title leaves a working draft, titled by OSF's default. Not worth failing for.
	_ = c.do(ctx, "PATCH", "/draft_registrations/"+d.ID+"/", patch, nil)
	return d, nil
}

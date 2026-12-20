package main

import (
	"context"
	"html"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
)

// A live OSF check: sends a locked plan as a draft registration, reads it back, then deletes
// the draft. OSF keeps an empty draft node behind, which the API won't delete and no list shows. Drafts are private and never registered.
// Run with RC_OSF_TOKEN=<token> RC_OSF_PROJECT=<project folder> RC_OSF_TAG=<lock tag>.
func TestOSFLive(t *testing.T) {
	tok, root, tag := os.Getenv("RC_OSF_TOKEN"), os.Getenv("RC_OSF_PROJECT"), os.Getenv("RC_OSF_TAG")
	if tok == "" || root == "" || tag == "" {
		t.Skip("set RC_OSF_TOKEN, RC_OSF_PROJECT and RC_OSF_TAG to try OSF")
	}
	repo, err := git.PlainOpen(root)
	if err != nil {
		t.Fatal(err)
	}
	p, err := planAt(repo, tag)
	if err != nil {
		t.Fatal(err)
	}
	locks, _ := readLocks(root)
	var l *Lock
	for i := range locks {
		if locks[i].Tag == tag {
			l = &locks[i]
		}
	}
	if l == nil {
		t.Fatalf("no lock %s", tag)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c := osfClient{token: tok}
	schema, err := c.template(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("template %s v%d (%s)", schema.Name, schema.Version, schema.ID)
	qs, err := c.questions(ctx, schema.ID)
	if err != nil {
		t.Fatal(err)
	}
	answers := osfAnswers(p, *l)
	responses := map[string]string{}
	for _, q := range qs {
		if text, ok := answers[normLabel(q.Label)]; ok && q.Text && strings.TrimSpace(text) != "" {
			responses[q.Key] = text
		} else if q.Required {
			t.Logf("left for OSF: %s", q.Label)
		}
	}
	t.Logf("%d questions, %d answered", len(qs), len(responses))
	title := "Construct Lab test, delete me (" + tag + ")"
	d, err := c.createDraft(ctx, schema.ID, responses, title)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("draft %s %s", d.ID, d.URL)
	var got struct {
		Data struct {
			Attributes struct {
				Title     string         `json:"title"`
				Responses map[string]any `json:"registration_responses"`
			} `json:"attributes"`
			Relationships struct {
				Branched struct {
					Links struct {
						Related struct {
							Href string `json:"href"`
						} `json:"related"`
					} `json:"links"`
				} `json:"branched_from"`
			} `json:"relationships"`
		} `json:"data"`
	}
	err = c.do(ctx, "GET", "/draft_registrations/"+d.ID+"/", nil, &got)
	node := got.Data.Relationships.Branched.Links.Related.Href
	defer func() {
		if derr := c.do(ctx, "DELETE", "/draft_registrations/"+d.ID+"/", nil, nil); derr != nil {
			t.Errorf("deleting the draft: %v", derr)
		}
		if c.do(ctx, "GET", "/draft_registrations/"+d.ID+"/", nil, nil) == nil {
			t.Errorf("the draft is still there")
		}
	}()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("title %q, made from %s", got.Data.Attributes.Title, node)
	if got.Data.Attributes.Title != title {
		t.Errorf("title: %q", got.Data.Attributes.Title)
	}
	for k, v := range responses {
		if s, _ := got.Data.Attributes.Responses[k].(string); html.UnescapeString(s) != v {
			t.Errorf("answer %s: sent %.60q, OSF has %.60q", k, v, s)
		}
	}
}

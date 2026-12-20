package main

// OpenTimestamps for plan locks. A pushed tag's date comes from the author's computer. An
// OpenTimestamps proof ties the lock record's SHA-256 to a Bitcoin block, through public calendar
// servers, so anyone can check the lock existed by then. Only the hash leaves the computer.
//
// The calendars answer at once with a pending proof. It becomes complete once the calendar's
// next Bitcoin transaction confirms, a few hours later. "ots upgrade" then fetches the rest and
// "ots verify" checks it (https://opentimestamps.org). The file written here is the standard
// detached format, as "ots stamp" writes it.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
)

// The detached timestamp file header (python-opentimestamps, core/serialize and timestamp.py).
var otsMagic = []byte("\x00OpenTimestamps\x00\x00Proof\x00\xbf\x89\xe2\xe8\x84\xe8\x92\x94")

const (
	otsVersion = 0x01
	otsSHA256  = 0x08 // the op that hashed the file
	otsFork    = 0xff // another branch follows at the same message
)

// otsCalendars are the public calendars "ots stamp" uses by default.
var otsCalendars = []string{
	"https://a.pool.opentimestamps.org",
	"https://b.pool.opentimestamps.org",
	"https://a.pool.eternitywall.com",
}

var otsClient = &http.Client{Timeout: 20 * time.Second}

// otsStamp asks each calendar to timestamp digest and returns the detached proof. It needs at
// least one answer.
func otsStamp(digest [32]byte, calendars []string) ([]byte, []string, error) {
	var parts [][]byte
	var errs []string
	for _, c := range calendars {
		req, err := http.NewRequest("POST", strings.TrimSuffix(c, "/")+"/digest", bytes.NewReader(digest[:]))
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		req.Header.Set("Accept", "application/vnd.opentimestamps.v1")
		req.Header.Set("User-Agent", "construct-lab")
		resp, err := otsClient.Do(req)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", c, err))
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 10000))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || len(b) == 0 {
			errs = append(errs, fmt.Sprintf("%s: %s", c, resp.Status))
			continue
		}
		parts = append(parts, b)
	}
	if len(parts) == 0 {
		return nil, errs, fmt.Errorf("no calendar answered: %s", strings.Join(errs, "; "))
	}
	var out bytes.Buffer
	out.Write(otsMagic)
	out.WriteByte(otsVersion)
	out.WriteByte(otsSHA256)
	out.Write(digest[:])
	// Each calendar's answer is a timestamp of the digest. All but the last follow a fork marker.
	for i, p := range parts {
		if i < len(parts)-1 {
			out.WriteByte(otsFork)
		}
		out.Write(p)
	}
	return out.Bytes(), errs, nil
}

// TimestampLock stamps a lock's record with OpenTimestamps, writes analysis/locks/vN.json.ots
// and commits it.
func (a *App) TimestampLock(root string, version int) (PlanState, error) {
	pr, err := readProject(root)
	if err != nil {
		return PlanState{}, err
	}
	dir := pr.Path
	rel := fmt.Sprintf("%s/v%d.json", locksDir, version)
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return PlanState{}, fmt.Errorf("reading the lock record: %w", err)
	}
	proof, _, err := otsStamp(sha256.Sum256(b), otsCalendars)
	if err != nil {
		return PlanState{}, err
	}
	out := rel + ".ots"
	if err := writeAtomic(filepath.Join(dir, filepath.FromSlash(out)), proof); err != nil {
		return PlanState{}, err
	}
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return PlanState{}, errors.New("the proof is written, but there's no git repo to commit it to")
	}
	wt, err := repo.Worktree()
	if err != nil {
		return PlanState{}, err
	}
	if _, err := wt.Add(out); err != nil {
		return PlanState{}, err
	}
	who := identity()
	if _, err := wt.Commit(fmt.Sprintf("Timestamp %s%d with OpenTimestamps\n\nThe proof covers the SHA-256 of %s. It completes once the calendars' Bitcoin\ntransaction confirms: run \"ots upgrade %s\", then \"ots verify\".", tagPrefix, version, rel, out), &git.CommitOptions{Author: &who}); err != nil {
		return PlanState{}, fmt.Errorf("committing the proof: %w", err)
	}
	return planState(dir)
}

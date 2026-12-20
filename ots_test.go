package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOTSStamp(t *testing.T) {
	var got [][]byte
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, b)
		if r.URL.Path != "/digest" || r.Header.Get("Accept") != "application/vnd.opentimestamps.v1" {
			t.Errorf("request: %s %v", r.URL.Path, r.Header)
		}
		w.Write([]byte{0xf0, 0x01, 0xaa}) // append one byte, then nothing: enough to check the framing
	}))
	defer ok.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer down.Close()

	d := sha256.Sum256([]byte("lock"))
	proof, errs, err := otsStamp(d, []string{ok.URL, down.URL, ok.URL})
	if err != nil || len(errs) != 1 || len(got) != 2 || !bytes.Equal(got[0], d[:]) {
		t.Fatalf("stamp: %v %v %d", err, errs, len(got))
	}
	want := append(append(append([]byte{}, otsMagic...), 0x01, 0x08), d[:]...)
	want = append(want, 0xff, 0xf0, 0x01, 0xaa, 0xf0, 0x01, 0xaa)
	if !bytes.Equal(proof, want) {
		t.Fatalf("proof:\n%x\nwant\n%x", proof, want)
	}
	if _, _, err := otsStamp(d, []string{down.URL}); err == nil {
		t.Error("no calendar answered, but no error")
	}
}

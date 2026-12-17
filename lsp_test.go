package main

import (
	"bytes"
	"io"
	"testing"
)

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func TestLspFramesRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	ls := &langServer{in: nopCloser{&buf}}
	msgs := []string{`{"jsonrpc":"2.0","id":1,"method":"initialize"}`, `{"a":"é ü 字"}`, `{}`}
	for _, m := range msgs {
		if err := ls.send([]byte(m)); err != nil {
			t.Fatal(err)
		}
	}
	// A header the reader doesn't know, and one message with no length, are skipped.
	buf.WriteString("Content-Type: application/vscode-jsonrpc; charset=utf-8\r\nContent-Length: 2\r\n\r\n[]")
	var got []string
	readFrames(&buf, func(b []byte) { got = append(got, string(b)) })
	want := append(msgs, "[]")
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("message %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestLspFramesStopAtTruncatedBody(t *testing.T) {
	r := bytes.NewBufferString("Content-Length: 10\r\n\r\n{\"a\":")
	n := 0
	readFrames(r, func([]byte) { n++ })
	if n != 0 {
		t.Fatalf("a cut-off body gave %d messages", n)
	}
}

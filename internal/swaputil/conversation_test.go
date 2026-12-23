package swaputil

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

func TestConversationFingerprint(t *testing.T) {
	first, family := conversationFingerprint([]byte(`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"}]}`))
	if first == 0 {
		t.Fatal("no fingerprint")
	}
	for name, body := range map[string]string{
		"next turn":      `{"chat_template_kwargs":{"enable_thinking":false},"messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"},{"role":"assistant","content":"a"},{"role":"user","content":"more"}]}`,
		"part and cache": `{"messages":[{"role":"system","content":[{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}]},{"role":"user","content":[{"type":"text","text":"hi"}]}]}`,
	} {
		if got, _ := conversationFingerprint([]byte(body)); got != first {
			t.Errorf("%s: not recognised as the same conversation", name)
		}
	}
	for name, body := range map[string]string{
		"other question, same instructions": `{"messages":[{"role":"system","content":"s"},{"role":"user","content":"hello"}]}`,
		"other instructions":                `{"messages":[{"role":"system","content":"z"},{"role":"user","content":"hi"}]}`,
	} {
		if got, _ := conversationFingerprint([]byte(body)); got == first || got == 0 {
			t.Errorf("%s: got %d", name, got)
		}
	}
	for body, same := range map[string]bool{
		`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"hello"}]}`:                true,
		`{"messages":[{"role":"system","content":"z"},{"role":"user","content":"hi"}]}`:                   false,
		`{"tools":[{"a":1}],"messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"}]}`: false,
	} {
		if _, got := conversationFingerprint([]byte(body)); (got == family) != same || got == 0 {
			t.Errorf("%s: same family = %v, want %v", body, got == family, same)
		}
	}
	if _, got := conversationFingerprint([]byte(`{"messages":[{"role":"user","content":"hi"}]}`)); got != 0 {
		t.Error("a conversation that shares nothing has a family")
	}
	for _, body := range []string{`{"prompt":"x"}`, `{"messages":[]}`, `{"input":"text"}`, `{"messages":[{"role":"system","content":"s"}]}`} {
		if got, _ := conversationFingerprint([]byte(body)); got != 0 {
			t.Errorf("%s: got %d, want none", body, got)
		}
	}
}

func TestConversationWithSession(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	headers := []string{"X-Session-ID"}
	if got := conversationWithSession(7, r, headers); got != 7 {
		t.Fatalf("got %d without a session", got)
	}
	r.Header.Set("X-Session-ID", "a")
	a := conversationWithSession(7, r, headers)
	r.Header.Set("X-Session-ID", "b")
	if b := conversationWithSession(7, r, headers); a == b || a == 7 {
		t.Fatal("sessions are not told apart")
	}
}

func TestPinSlot(t *testing.T) {
	for _, tc := range []struct {
		path, body string
		slot       int
		want       string
	}{
		{"/v1/chat/completions", `{"model":"m"}`, 1, "1"},
		{"/v1/chat/completions", `{"model":"m"}`, -1, ""},
		{"/v1/chat/completions", `{"id_slot":0}`, 1, "0"},
		{"/v1/chat/completions", `{"n":2}`, 1, ""},
		{"/v1/embeddings", `{"model":"m"}`, 1, ""},
		{"/v1/chat/completions", `not json`, 1, ""},
	} {
		r := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		if err := PinSlot(r, tc.slot); err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r.Body)
		if got := gjson.GetBytes(body, "id_slot").Raw; got != tc.want || r.ContentLength != int64(len(body)) {
			t.Errorf("%s %s: id_slot %q, want %q (length %d of %d)", tc.path, tc.body, got, tc.want, r.ContentLength, len(body))
		}
	}
}

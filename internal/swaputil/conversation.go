package swaputil

import (
	"bytes"
	"hash/maphash"
	"io"
	"net/http"
	"strconv"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// The seed is random per process, so fingerprints mean nothing outside it.
var conversationSeed = maphash.MakeSeed()

// conversationFingerprint identifies a conversation by how it starts: every
// message up to the first one from the user. Clients resend that start on each
// turn. family identifies what comes before that message, tools included, which
// different conversations of one agent share. Both are zero when the body
// carries no conversation, and family also when nothing comes before.
func conversationFingerprint(body []byte) (conversation, family uint64) {
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() {
		if messages = gjson.GetBytes(body, "input"); !messages.IsArray() {
			return 0, 0
		}
	}
	var h maphash.Hash
	h.SetSeed(conversationSeed)
	for _, key := range []string{"system", "instructions"} {
		hashContent(&h, gjson.GetBytes(body, key))
	}
	found, shared := false, false
	for _, key := range []string{"system", "instructions"} {
		shared = shared || gjson.GetBytes(body, key).Exists()
	}
	messages.ForEach(func(_, message gjson.Result) bool {
		role := message.Get("role").String()
		if role == "user" {
			tools := gjson.GetBytes(body, "tools")
			if shared || tools.Exists() {
				family = max(1, maphash.String(conversationSeed, strconv.FormatUint(h.Sum64(), 16)+"\x00"+tools.Raw))
			}
		}
		shared = true
		h.WriteString(role)
		h.WriteByte(0)
		hashContent(&h, message.Get("content"))
		found = role == "user"
		return !found
	})
	if !found {
		return 0, 0
	}
	return max(1, h.Sum64()), family
}

// hashContent treats a string and a single text part alike, and skips part
// fields such as cache_control that clients move between turns.
func hashContent(h *maphash.Hash, content gjson.Result) {
	if !content.IsArray() {
		h.WriteString(content.String())
		h.WriteByte(0)
		return
	}
	content.ForEach(func(_, part gjson.Result) bool {
		if text := part.Get("text"); text.Exists() {
			h.WriteString(text.String())
		} else {
			h.WriteString(part.Raw)
		}
		h.WriteByte(0)
		return true
	})
}

// conversationWithSession separates equal starts that belong to different
// client sessions, when the client says which session it is.
func conversationWithSession(conversation uint64, r *http.Request, headers []string) uint64 {
	if conversation == 0 {
		return 0
	}
	for _, name := range headers {
		if session := r.Header.Get(name); session != "" {
			return max(1, maphash.String(conversationSeed, strconv.FormatUint(conversation, 16)+"\x00"+session))
		}
	}
	return conversation
}

// PinSlot asks llama-server to use one slot. Left to itself it reuses any idle
// slot whose prompt is 10% alike, so two conversations that share a system
// prompt overwrite each other. A slot chosen by the client is respected.
func PinSlot(r *http.Request, slot int) error {
	if slot < 0 || r.Body == nil || r.Method != http.MethodPost {
		return nil
	}
	switch r.URL.Path {
	case "/v1/chat/completions", "/chat/completions", "/v1/completions", "/completions", "/completion",
		"/v1/messages", "/messages", "/v1/responses", "/responses":
	default:
		return nil
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if gjson.ValidBytes(body) && !gjson.GetBytes(body, "id_slot").Exists() && gjson.GetBytes(body, "n").Int() <= 1 {
		if pinned, err := sjson.SetBytes(body, "id_slot", slot); err == nil {
			body = pinned
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	r.TransferEncoding = nil
	return nil
}

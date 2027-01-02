package scheduler

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

type conversationRig struct {
	t    *testing.T
	s    *FIFO
	f    *fakePlacementEffects
	now  *time.Time
	next int
}

// newConversationRig starts with both copies of "m" ready, two slots each, and
// no remembered conversation.
func newConversationRig(t *testing.T) *conversationRig {
	t.Helper()
	f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, 2))
	model := replicaModel(16*placementGiB, 2)
	model.LlamaServer = true
	model.Slots = 2
	s, now := newReplicaFIFO(t, f, map[string]PlacementModel{"m": model}, nil, 2)
	r := &conversationRig{t: t, s: s, f: f, now: now}
	for i := 0; i < 3; i++ {
		r.ask(0)
	}
	completeReplicaLoad(t, s, f, "m")
	completeReplicaLoad(t, s, f, ReplicaKey("m"))
	for _, grant := range f.grants {
		r.finish(grant)
	}
	for _, key := range []string{"m", ReplicaKey("m")} {
		if s.placement.residents[key] == nil {
			t.Fatalf("copy %s is not resident", key)
		}
		s.setVerifiedSlots(s.placement.residents[key], 2)
		s.placement.residents[key].slots = nil
	}
	f.grants = nil
	return r
}

func (r *conversationRig) ask(conversation uint64) string {
	r.next++
	id := fmt.Sprintf("r%d", r.next)
	r.s.OnRequest(HandlerReq{
		Model: "m", Ctx: replicaContext(id), RequestID: id, Revision: 1, Sequence: uint64(r.next), Inference: true,
		Conversation: conversation, Slot: NoSlot,
		Admit: make(chan error, 1), Respond: make(chan HandlerResp, 1), PositionCh: make(chan int, 1),
	})
	return id
}

func (r *conversationRig) grant(id string) *placementGrant {
	for i := range r.f.grants {
		if r.f.grants[i].req.RequestID == id {
			return &r.f.grants[i]
		}
	}
	return nil
}

func (r *conversationRig) served(id string) placementGrant {
	r.t.Helper()
	grant := r.grant(id)
	if grant == nil || !grant.serve {
		r.t.Fatalf("request %s was not served", id)
	}
	return *grant
}

func (r *conversationRig) finish(grant placementGrant) {
	r.s.OnServeDone(ServeDoneEvent{ModelID: grant.model, RequestID: grant.req.RequestID, Inference: true})
}

func TestConversation_ReturnsToItsCopyAndSlot(t *testing.T) {
	r := newConversationRig(t)
	home := map[uint64]place{}
	seen := map[place]bool{}
	// One at a time: load alone would send all four to the first copy.
	for c := uint64(1); c <= 4; c++ {
		grant := r.served(r.ask(c))
		at := place{grant.model, grant.req.Slot}
		if at.slot == NoSlot || seen[at] {
			t.Fatalf("conversation %d overwrote another at %+v", c, at)
		}
		seen[at], home[c] = true, at
		*r.now = r.now.Add(time.Second)
		r.finish(grant)
	}
	for turn := 0; turn < 3; turn++ {
		for _, order := range [][]uint64{{4, 1, 3, 2}} {
			var open []placementGrant
			for _, c := range order {
				grant := r.served(r.ask(c))
				if got := (place{grant.model, grant.req.Slot}); got != home[c] {
					t.Fatalf("turn %d: conversation %d went to %+v, its context is at %+v", turn, c, got, home[c])
				}
				open = append(open, grant)
			}
			for _, grant := range open {
				r.finish(grant)
			}
		}
	}
}

// fillHome leaves conversation 1 known on a copy whose two slots are busy.
func fillHome(r *conversationRig, tokens int) (home string, busy []placementGrant) {
	r.t.Helper()
	first := r.served(r.ask(1))
	home = first.model
	r.s.OnPromptRead(PromptRead{Instance: home, Conversation: 1, Read: tokens, ReadTime: time.Duration(tokens) * time.Millisecond})
	r.finish(first)
	r.s.placement.residents[home].serviceTime = 10 * time.Second
	for i := 0; i < 2; i++ {
		req := HandlerReq{
			Model: "m", Ctx: replicaContext("busy"), RequestID: fmt.Sprintf("busy%d", i), Inference: true, Conversation: uint64(100 + i),
			PlacementMode: "instance", GPUUUIDs: []string{home},
			Admit: make(chan error, 1), Respond: make(chan HandlerResp, 1), PositionCh: make(chan int, 1),
		}
		r.s.OnRequest(req)
		busy = append(busy, r.served(req.RequestID))
	}
	return home, busy
}

func TestConversation_WaitsOnlyWhileCheaperThanReadingAgain(t *testing.T) {
	r := newConversationRig(t)
	home, busy := fillHome(r, 60000)
	// The second busy request took conversation 1's slot; give it back so the
	// copy still holds its 60 s of context.
	r.s.placement.residents[home].slots[0].conversation = 1
	r.s.placement.residents[home].slots[0].tokens = 60000

	id := r.ask(1)
	if r.grant(id) != nil {
		t.Fatal("a 10 s wait should beat reading for 60 s")
	}
	if _, ok := r.s.NextPlacementDelay(); !ok {
		t.Fatal("a waiting conversation must be looked at again without other traffic")
	}
	r.finish(busy[0])
	if got := r.served(id); got.model != home {
		t.Fatalf("served by %s, context is on %s", got.model, home)
	}
}

func TestConversation_NeverWaitsLongerThanReadingAgain(t *testing.T) {
	r := newConversationRig(t)
	home, _ := fillHome(r, 20000)
	r.s.placement.residents[home].slots[0].conversation = 1
	r.s.placement.residents[home].slots[0].tokens = 20000

	id := r.ask(1)
	if r.grant(id) != nil {
		t.Fatal("expected to wait at first")
	}
	*r.now = r.now.Add(21 * time.Second)
	r.s.OnPlacementTimer()
	if got := r.served(id); got.model == home {
		t.Fatal("the busy copy cannot have served it")
	}
}

func TestConversation_ShortContextMovesAtOnce(t *testing.T) {
	r := newConversationRig(t)
	home, _ := fillHome(r, 500)
	r.s.placement.residents[home].slots[0].conversation = 1
	r.s.placement.residents[home].slots[0].tokens = 500
	if got := r.served(r.ask(1)); got.model == home {
		t.Fatal("reading for 0.5 s should beat a 10 s wait")
	}
}

// One request is running on "m" and the other copy is idle. Going there must
// cost less than sharing, both for a known conversation and for a new one.
func TestConversation_SharesOutUnlessReadingTakesLonger(t *testing.T) {
	for name, tc := range map[string]struct {
		tokens int
		want   string
	}{
		"short context": {500, ReplicaKey("m")},
		"long context":  {60000, "m"},
	} {
		start := func(t *testing.T) *conversationRig {
			r := newConversationRig(t)
			first := r.served(r.ask(1))
			r.s.OnPromptRead(PromptRead{Instance: first.model, Conversation: 1, Read: tc.tokens, ReadTime: time.Duration(tc.tokens) * time.Millisecond})
			r.finish(first)
			for _, resident := range r.s.placement.residents {
				resident.serviceTime = 10 * time.Second
			}
			if busy := r.served(r.ask(2)); first.model != "m" || busy.model != "m" {
				t.Fatalf("first on %s, second on %s", first.model, busy.model)
			}
			return r
		}
		t.Run(name+"/known", func(t *testing.T) {
			r := start(t)
			if got := r.served(r.ask(1)); got.model != tc.want {
				t.Fatalf("served by %s want %s", got.model, tc.want)
			}
		})
		t.Run(name+"/new", func(t *testing.T) {
			r := start(t)
			r.s.placement.residents["m"].slots[0] = conversationSlot{}
			other := r.s.slotsOf(r.s.placement.residents[ReplicaKey("m")])
			for i := range other {
				other[i] = conversationSlot{conversation: uint64(50 + i), tokens: tc.tokens, worth: float64(tc.tokens) + 1}
			}
			if got := r.served(r.ask(3)); got.model != tc.want {
				t.Fatalf("served by %s want %s", got.model, tc.want)
			}
		})
	}
}

func TestConversation_ForgottenWithItsCopy(t *testing.T) {
	r := newConversationRig(t)
	first := r.served(r.ask(1))
	r.finish(first)
	delete(r.s.placement.residents, first.model)
	if _, ok := r.s.conversationSlotOn(first.model, 1); ok {
		t.Fatal("an unloaded copy still claims a conversation")
	}
}

func TestConversation_ManualInstanceWins(t *testing.T) {
	r := newConversationRig(t)
	first := r.served(r.ask(1))
	r.finish(first)
	other := ReplicaKey("m")
	if first.model == other {
		other = "m"
	}
	r.s.OnRequest(HandlerReq{
		Model: "m", Ctx: replicaContext("manual"), RequestID: "manual", Inference: true, Conversation: 1,
		PlacementMode: "instance", GPUUUIDs: []string{other},
		Admit: make(chan error, 1), Respond: make(chan HandlerResp, 1), PositionCh: make(chan int, 1),
	})
	if got := r.served("manual"); got.model != other {
		t.Fatalf("served by %s, the operator chose %s", got.model, other)
	}
	// The conversation now lives where it was last served.
	if got := r.served(r.ask(1)); got.model != other {
		t.Fatalf("served by %s after moving to %s", got.model, other)
	}
}

// A backend may keep more slots than it serves at once: the spare ones hold
// contexts, so eight conversations fit in two copies serving two each.
func TestConversation_SpareSlotsRememberMore(t *testing.T) {
	r := newConversationRig(t)
	for _, key := range []string{"m", ReplicaKey("m")} {
		r.s.setVerifiedSlots(r.s.placement.residents[key], 4)
		r.s.placement.residents[key].slots = nil
	}
	home, seen := map[uint64]place{}, map[place]bool{}
	for turn := 0; turn < 3; turn++ {
		for c := uint64(1); c <= 8; c++ {
			grant := r.served(r.ask(c))
			at := place{grant.model, grant.req.Slot}
			if turn == 0 {
				if at.slot == NoSlot || seen[at] {
					t.Fatalf("conversation %d overwrote another at %+v", c, at)
				}
				seen[at], home[c] = true, at
			} else if at != home[c] {
				t.Fatalf("turn %d: conversation %d went to %+v, its context is at %+v", turn, c, at, home[c])
			}
			*r.now = r.now.Add(time.Second)
			r.finish(grant)
		}
	}
	for i, id := range []string{r.ask(11), r.ask(12), r.ask(13), r.ask(14)} {
		if r.grant(id) == nil {
			t.Fatalf("request %d should fit the serving limit", i)
		}
	}
	if r.grant(r.ask(15)) != nil {
		t.Fatal("spare slots must not raise how many requests are served at once")
	}
}

// Four long conversations fill both copies while one-off questions keep
// arriving: the questions must overwrite each other, not a long context.
func TestConversation_OneOffsDoNotEvictLongContexts(t *testing.T) {
	r := newConversationRig(t)
	say := func(c uint64, tokens int) placementGrant {
		grant := r.served(r.ask(c))
		r.s.OnPromptRead(PromptRead{Instance: grant.model, Conversation: c, Read: tokens, ReadTime: time.Duration(tokens) * time.Millisecond})
		*r.now = r.now.Add(time.Second)
		r.finish(grant)
		return grant
	}
	home := map[uint64]string{}
	for c := uint64(1); c <= 3; c++ {
		home[c] = say(c, 60000).model
	}
	for i := uint64(0); i < 20; i++ {
		say(1000+i, 1000)
		c := i%3 + 1
		if _, ok := r.s.conversationSlotOn(home[c], c); !ok {
			t.Fatalf("one-off %d overwrote conversation %d", i, c)
		}
		if got := say(c, 60000).model; got != home[c] {
			t.Fatalf("conversation %d moved from %s to %s", c, home[c], got)
		}
	}
}

func TestConversation_AbandonedContextIsReleased(t *testing.T) {
	r := newConversationRig(t)
	grant := r.served(r.ask(1))
	r.s.OnPromptRead(PromptRead{Instance: grant.model, Conversation: 1, Read: 60000, ReadTime: time.Minute})
	r.finish(grant)
	for c := uint64(2); c < 60; c++ {
		grant := r.served(r.ask(c))
		r.s.OnPromptRead(PromptRead{Instance: grant.model, Conversation: c, Read: 10000, ReadTime: 10 * time.Second})
		r.finish(grant)
	}
	if _, ok := r.s.conversationSlotOn(grant.model, 1); ok {
		t.Fatal("a conversation nobody returned to still holds its slot")
	}
}

// Both copies always serve two requests each. With two slots a fifth
// conversation makes them overwrite each other; with four, eight fit.
func TestConversation_MoreConversationsThanServed(t *testing.T) {
	for _, conversations := range []uint64{4, 5, 8} {
		two, _ := crowdedConversations(t, conversations, 2)
		four, _ := crowdedConversations(t, conversations, 4)
		// Filling every slot exactly, a few turns may collide while each
		// conversation finds its place.
		if (conversations < 8 && four != 0) || (conversations == 8 && four*10 > two) {
			t.Errorf("%d conversations over eight slots read %d turns again", conversations, four)
		}
		if conversations > 4 && two == 0 {
			t.Errorf("%d conversations cannot fit in four slots", conversations)
		}
	}
}

// crowdedConversations runs conversations that answer in 3 s and return 1 s
// later, and reports how many turns read their context again.
func crowdedConversations(t *testing.T, conversations uint64, slots int) (reread, turns int) {
	t.Helper()
	r := newConversationRig(t)
	for _, key := range []string{"m", ReplicaKey("m")} {
		r.s.setVerifiedSlots(r.s.placement.residents[key], slots)
		r.s.placement.residents[key].slots = nil
	}
	r.s.placement.cfg.MaxQueuedRequestsPerModel = 10
	const tokens = 10000
	perConv := map[uint64]int{}
	longest := time.Duration(0)
	last := map[uint64]place{}
	type running struct {
		c   uint64
		end time.Time
		g   placementGrant
	}
	var active []running
	waiting := map[string]uint64{}
	asked := map[string]time.Time{}
	back := map[uint64]time.Time{}
	for c := uint64(1); c <= conversations; c++ {
		back[c] = *r.now
	}
	for step := 0; step < 1200; step++ {
		for i := 0; i < len(active); i++ {
			if a := active[i]; !r.now.Before(a.end) {
				active = append(active[:i], active[i+1:]...)
				i--
				back[a.c] = r.now.Add(time.Second)
				r.finish(a.g)
			}
		}
		for c := uint64(1); c <= conversations; c++ {
			if at, ok := back[c]; ok && !r.now.Before(at) {
				delete(back, c)
				id := r.ask(c)
				waiting[id], asked[id] = c, *r.now
			}
		}
		r.s.OnPlacementTimer()
		for id, c := range waiting {
			grant := r.grant(id)
			if grant == nil {
				continue
			}
			if !grant.serve {
				t.Fatalf("conversation %d was refused: %v", c, grant.err)
			}
			delete(waiting, id)
			longest = max(longest, r.now.Sub(asked[id]))
			at := place{grant.model, grant.req.Slot}
			took, cached := 3*time.Second, tokens
			if holder(last, at) != c {
				took, cached = 13*time.Second, 0
				if turns > 20 {
					reread++
				}
			}
			for other, where := range last {
				if where == at {
					delete(last, other)
				}
			}
			last[c] = at
			turns++
			perConv[c]++
			r.s.OnPromptRead(PromptRead{Instance: grant.model, Conversation: c, Read: tokens - cached + 20, Cached: cached, ReadTime: time.Duration(tokens-cached+20) * time.Millisecond})
			active = append(active, running{c, r.now.Add(took), *grant})
		}
		*r.now = r.now.Add(500 * time.Millisecond)
	}
	for id := range waiting {
		longest = max(longest, r.now.Sub(asked[id]))
	}
	for c := uint64(1); c <= conversations; c++ {
		if perConv[c] == 0 {
			t.Errorf("conversation %d was never answered", c)
		}
	}
	t.Logf("%v; %d of %d turns read again, longest wait %s", perConv, reread, turns, longest)
	if longest > 40*time.Second {
		t.Errorf("a request waited %s", longest)
	}
	return reread, turns
}

type place struct {
	copy string
	slot int
}

func holder(last map[uint64]place, at place) uint64 {
	for c, where := range last {
		if where == at {
			return c
		}
	}
	return 0
}

// Agents of two kinds keep starting new conversations. Each should take a slot
// of its own kind, unless the backend turns out to reuse nothing.
func TestConversation_NewOnesPreferTheirPromptFamily(t *testing.T) {
	const prompt = 10000
	run := func(reuses bool) (shared, total int) {
		r := newConversationRig(t)
		held := map[place]uint64{}
		for i := uint64(1); i <= 60; i++ {
			family := i%2 + 1
			id := fmt.Sprintf("agent-%d", i)
			r.s.OnRequest(HandlerReq{
				Model: "m", Ctx: replicaContext(id), RequestID: id, Inference: true, Conversation: i, PromptFamily: family, Slot: NoSlot,
				Admit: make(chan error, 1), Respond: make(chan HandlerResp, 1), PositionCh: make(chan int, 1),
			})
			grant := r.served(id)
			at, cached := place{grant.model, grant.req.Slot}, 0
			if held[at] == family {
				shared++
				if reuses {
					cached = prompt
				}
			}
			held[at] = family
			total++
			size := prompt + int(i%7)*100
			r.s.OnPromptRead(PromptRead{Instance: grant.model, Conversation: i, Read: size - cached, Cached: cached, ReadTime: 10 * time.Second})
			*r.now = r.now.Add(time.Second)
			r.finish(grant)
		}
		return shared, total
	}
	if shared, total := run(true); shared < total-6 {
		t.Errorf("only %d of %d new conversations found their system prompt", shared, total)
	}
	if shared, total := run(false); shared == total {
		t.Error("the preference must fade when the backend reuses nothing")
	}
}

func TestConversation_FamilyDoesNotCostALongContext(t *testing.T) {
	r := newConversationRig(t)
	resident := r.s.placement.residents["m"]
	r.s.placement.families["m"] = map[uint64]promptFamily{7: {reused: 10000, observed: true}}
	slots := r.s.slotsOf(resident)
	slots[0] = conversationSlot{conversation: 1, family: 7, tokens: 90000, worth: 90001}
	slots[1] = conversationSlot{conversation: 2, family: 8, tokens: 12000, worth: 12001}
	if got := r.s.slotToOverwrite(resident, 7); got != 1 {
		t.Fatalf("took slot %d: saving 10000 tokens costs 90000", got)
	}
	slots[0].tokens, slots[0].worth = 11000, 11001
	if got := r.s.slotToOverwrite(resident, 7); got != 0 {
		t.Fatalf("took slot %d instead of its own family's", got)
	}
}

func TestFIFOPlacement_NoStartNeedsAReadyCopy(t *testing.T) {
	r := newConversationRig(t)
	ask := func(id string) error {
		admit := make(chan error, 1)
		r.s.OnRequest(HandlerReq{Model: "m", Ctx: replicaContext(id), RequestID: id, NoStart: true, Admit: admit, Respond: make(chan HandlerResp, 1), PositionCh: make(chan int, 1)})
		return <-admit
	}
	if err := ask("ready"); err != nil {
		t.Fatalf("refused although a copy is ready: %v", err)
	}
	clear(r.s.placement.residents)
	if err := ask("unloaded"); !errors.Is(err, swaputil.ErrModelNotLoaded) {
		t.Fatalf("got %v, want the model not to be started", err)
	}
}

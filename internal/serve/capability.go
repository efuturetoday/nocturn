package serve

import (
	"slices"

	"github.com/efuturetoday/nocturn/internal/auth"
)

// capabilities is what a class of device may do, and capabilitiesOf below is the ONE place a class
// is ever interpreted.
//
// The split follows the permission tree's holders: the category is stored where the thing lives
// (internal/permtree there, internal/auth here) and the single site that turns it into authority
// lives where things are assembled (internal/workspace there, this package here). Before this, two independent decisions
// each inlined their own "is it an app" comparison — which is how a third capability quietly becomes
// a third comparison, and how adding a class turns into a search.
//
// Every field is a capability the holder may exercise, so the zero value is a device that may do
// nothing. A class nobody has taught this function about therefore lands on the safe side by
// construction rather than by anyone remembering to handle it.
type capabilities struct {
	approve      bool // answer an out-of-band approval
	enrol        bool // bring further devices into the household
	captureAudio bool // make an appliance record its microphone to disk
	bootstrap    bool // arm a fresh pairing code, opening the door from nothing
	manage       bool // add, rename or remove a workspace and what it is made of
	tools        bool // call the tools a workspace exposes over MCP (/mcp), each call gated
	// chat is the typed assistant and the household as a surface shows it: chats and their live
	// events, every list a surface reads, the inbox. A command of any domain but voice, capture, join
	// and device takes it, and so does being sent the household's broadcasts (receives).
	chat bool
	// speak is holding a spoken session of one's own (the voice domain) and being sent what that
	// session tells its device.
	speak bool
}

// stream is a kind of message the daemon sends, by whom it is for. What a connection is sent is a
// question about its class, answered by receives; a hub's delivery names the stream and asks nothing
// else.
type stream int

// The zero stream is none, which no class receives.
const (
	// streamHousehold is what every surface follows: chat activity and live chat events, the lists a
	// surface shows, notifications. Broadcast.
	streamHousehold stream = iota + 1
	// streamSession is what drives a device's own spoken session or recording: its state, the
	// interrupt that drops its buffered speech, capture.start and capture.stop. Addressed to one
	// device.
	streamSession
	// streamConversation is the words of a device's own spoken session: the committed lines and the
	// tools that finished. Addressed to one device, and read only by a device that shows a transcript.
	streamConversation
)

// receives reports whether a connection with these capabilities is sent messages of stream s.
//
// It is the one place that decides it. An appliance is the reason: its firmware recognises a control
// message by a word anywhere in the text, so a chat token or a transcript line naming that word would
// be obeyed as if the daemon had sent it, and the cure is that nothing outside its contract reaches it
// at all. The words of its conversation are not part of that contract: they are text a person or the
// model chose, they can say anything, and a speaker has nothing to show them on.
func (c capabilities) receives(s stream) bool {
	switch s {
	case streamHousehold, streamConversation:
		return c.chat
	case streamSession:
		return c.speak
	default:
		return false
	}
}

// manage is a capability rather than a gated action, and that is a decision worth stating because
// installing a skill plainly grants authority.
//
// The gate exists for one threat: the MODEL exercising legitimate tools under instructions somebody
// smuggled into its context, judged by a human on a device the injection cannot reach. Adding a
// workspace or installing an MCP server is the opposite shape — a human command from an
// authenticated device — and routing it through the approval broker would ask the phone to confirm
// what the phone just tapped, framed by gate.Action{Kind, Target}, which exists to describe what the
// MODEL wants. The precedent is device.forget: revoking a device is heavier than installing a skill
// and it is a capability check, not an approval.
//
// A stolen bearer changes nothing either. App and web already hold approve — the power to release
// gated file and network writes — and the command line's bearer is a 0600 file beside the vault, so
// whoever has it holds the directory anyway. manage grants none of them something they did not
// already dominate.
//
// The appliance is the one class without it, and that is the whole point of having the bit: a device
// with no authenticated input path must not be able to add an MCP server to the household.

// covers reports whether c permits everything other does — the subset test behind "you may not
// enrol a device more capable than yourself".
func (c capabilities) covers(other capabilities) bool {
	return (!other.approve || c.approve) &&
		(!other.enrol || c.enrol) &&
		(!other.captureAudio || c.captureAudio) &&
		(!other.bootstrap || c.bootstrap) &&
		(!other.manage || c.manage) &&
		(!other.tools || c.tools) &&
		(!other.chat || c.chat) &&
		(!other.speak || c.speak)
}

// capabilitiesOf maps a device class to what it may do.
func capabilitiesOf(class auth.Class) capabilities {
	switch class {
	case auth.ClassApp:
		// Someone identified is holding it, so its answer is that person's answer, and it is the
		// thing a household is administered from.
		//
		// tools, because a household member may call what the household exposes, and so that an app
		// covers an agent and can enrol one. speak, because the app holds spoken sessions of its own,
		// and so that it covers an appliance and can enrol one.
		return capabilities{approve: true, enrol: true, captureAudio: true, manage: true, tools: true, chat: true, speak: true}
	case auth.ClassAppliance:
		// A spoken session of its own and nothing else. It has no authenticated input path, so it can
		// neither consent on anyone's behalf nor vouch for a new device — and the approval broker
		// takes the FIRST answer it receives, so one that could approve would outrace the phone it
		// exists to defer to.
		//
		// Not chat, and that is what makes its bearer worth little to whoever lifts it from the flash:
		// it drives no typed assistant and reads no chat, list or inbox, and it is sent none of the
		// household's broadcasts (receives). What it may do is what it is for — speak in its own
		// room.
		//
		// Not captureAudio either, and that one is worth saying out loud: an appliance asking a
		// second appliance to record a room would be a device in the hallway turning on a microphone
		// in the bedroom, with nobody having asked for it.
		return capabilities{speak: true}
	case auth.ClassTool:
		// The local command line. It may start a recording, because enrolling a voice needs one and
		// whoever runs the binary already holds the workspace. It approves nothing: a tool that can
		// switch on a microphone must still not be able to release a gated action.
		//
		// It alone may arm a pairing code, and that is the whole of `nocturn pair`. Its bearer lives in
		// a 0600 file beside the vault, so holding it already means holding the workspace — opening a
		// door to a house you are standing inside adds no authority, it only makes the door openable
		// again at 3am six months later instead of only in the first five minutes after a restart.
		//
		// Deliberately NOT given to app or web: a device that can already relay a join code has a way
		// to bring another one in, and handing it this as well would let a phone mint disk-equivalent
		// authority through POST /devices — because covers() would then say an app covers a tool.
		//
		// It DOES manage, and for the same reason it may arm a code: its bearer is a 0600 file beside
		// the vault, so it already holds the directory it would be managing. Withholding it would not
		// stop anything — `mkdir` needs no permission — it would only stop the running daemon NOTICING,
		// which means a restart to pick up what the same person just wrote. Refusing a capability that
		// changes nothing but the need to restart is not caution, it is an obstacle.
		//
		// tools, so that it covers an agent; it gives one its credential through handleAgentEnrol,
		// not through enrol, which would make the household look like it needs no pairing code.
		//
		// chat, for the same reason it manages: whoever holds this bearer holds the transcripts on disk.
		// Not speak: the command line holds no spoken session.
		return capabilities{captureAudio: true, bootstrap: true, manage: true, tools: true, chat: true}
	case auth.ClassWeb:
		// A browser holding the page this daemon served. It got here the same way the app did — a
		// bootstrap code printed on the daemon's own stderr, or a join code relayed by an
		// already-paired device — so there is a person at it and its answer is that person's answer.
		//
		// Not captureAudio, and that is the one difference from ClassApp. Turning on an appliance's
		// microphone from a browser tab is a longer reach than a session in localStorage earns, and
		// nothing the browser UI does needs it. It also keeps covers() honest: a web device does not
		// cover ClassTool, so it cannot mint one.
		//
		// speak, because the page is the app's own bundle, voice screen included.
		return capabilities{approve: true, enrol: true, manage: true, tools: true, chat: true, speak: true}
	case auth.ClassAgent:
		// Only tools. It approves nothing — the broker takes the first answer, and an agent that could
		// answer would approve its own requests — and it administers nothing, enrols nothing, records
		// nothing, reads no chat and holds no spoken session. Each call it makes is decided in its own column of the permission tree
		// (workspace.CallRemote), which offers nothing the owner did not set, and an ask there is
		// asked of a person every time.
		return capabilities{tools: true}
	default:
		// Including ClassUnknown: an unrecognised class is not a reason to guess generously.
		return capabilities{}
	}
}

// householdCanEnrol reports whether anything already registered could bring a further device in by
// itself.
//
// It is the answer to "does this household still need a pairing code?", and it lives here because
// that is a question about what a class may DO. Two callers ask it — serveOn, deciding whether to arm
// a code at startup, and handleDaemon, telling a client which way in to offer — and they MUST agree:
// a daemon that armed no code while its clients showed a code field, or the reverse, is exactly the
// dead end this whole shape exists to remove. One function, so they cannot drift.
//
// The test is a capability rather than "is the registry empty", and the difference is the flow: the
// daemon enrols its own command line (ClassTool) at startup, and an appliance may be enrolled on
// someone's behalf. Neither can relay a join code, so counting them as "a device is paired" would
// retire the only code that could pair a first phone — a household nobody can ever enter.
func householdCanEnrol(devices *auth.Store) bool {
	return slices.ContainsFunc(devices.Classes(), func(c auth.Class) bool { return capabilitiesOf(c).enrol })
}

// classFor maps how a holder presents itself — the platform it already sends for push routing — to
// the class it is enrolled as.
//
// It lives beside capabilitiesOf on purpose. That one owns what a class MEANS; this one owns which
// class a holder GETS, and keeping them adjacent is what makes adding a class two cases in one file
// instead of a search. In particular the pairing handlers call this and store the answer: they never
// branch on a class themselves, and the class is never a field the caller can set.
//
// platform is client-supplied and therefore not a fact, which is fine because it is not load-bearing.
// The two classes reachable from here both already require redeeming a bootstrap code printed on the
// daemon's own stderr or a join code relayed by an existing device, so lying about the platform buys
// captureAudio at most. ClassTool and ClassAppliance are not reachable from here at all — those go
// through POST /devices, where covers() is the control.
//
// A platform nobody has taught this function about is reported as unrecognised rather than mapped to
// ClassUnknown and stored. Both are fail-closed — capabilitiesOf answers ClassUnknown with
// capabilities{} — but only one is legible: enrolling the unrecognised holder anyway would hand back
// a bearer that pairs successfully and then silently cannot do anything, which reads as a broken
// daemon. The caller refuses the pairing instead, and it branches on ok, never on the class.
func classFor(platform string) (auth.Class, bool) {
	switch platform {
	case "ios", "android":
		return auth.ClassApp, true
	case "web":
		return auth.ClassWeb, true
	default:
		return auth.ClassUnknown, false
	}
}

// agentClass is the class a remote agent's credential gets (handleAgentEnrol). It is here, beside the
// rest of what a class means, so the handler that mints it names no class itself.
func agentClass() auth.Class { return auth.ClassAgent }

// RemoteAgents lists, when called, the ids of the paired devices of the remote agent's class (ADR-25):
// the ones a workspace exposed tools to before the permission tree, and so the ones whose columns
// mcp-server.json is carried into (workspace.Host.RemoteDevices).
func RemoteAgents(devices *auth.Store) func() []string {
	return func() []string {
		var out []string
		for _, d := range devices.List() {
			if d.Class == agentClass() {
				out = append(out, d.ID)
			}
		}
		return out
	}
}

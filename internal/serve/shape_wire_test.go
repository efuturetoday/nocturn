package serve

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/view"
)

// The bytes the app reads, pinned for every message that carries a view.
//
// Each of these messages carries something a domain package owns — a chat's metadata, a transcript,
// the device roster, a workspace's extensions — mapped into internal/view, and the app reads it by
// field name (its types are generated from these structs: tygo.yaml). A field renamed, added
// or dropped in the domain or in a view must not reach the wire unnoticed, so the expected JSON is
// written out here byte for byte: field names, order, what is omitted when empty, and null against []
// for a list that has nothing in it. Where a mapping decides one of those, the message is built
// through it from the domain values a handler has in hand.

// shapeTime has nanoseconds and an offset, so the instant's encoding is pinned along with its name.
var shapeTime = time.Date(2026, 3, 1, 9, 30, 0, 123456789, time.FixedZone("", 3600))

func TestWireShape_Outbound(t *testing.T) {
	full := chat.Meta{
		ID: "c1", Name: "Groceries", Source: chat.Source("agent"), Agent: "shopper",
		Created: shapeTime, Updated: shapeTime.Add(time.Minute), Read: shapeTime.Add(2 * time.Minute),
		Turns: 3, Preview: "milk, eggs",
	}
	bare := chat.Meta{ID: "c2", Name: "", Source: chat.Source("user"), Created: shapeTime, Updated: shapeTime}

	messages := []agentkit.Message{
		{Role: agentkit.Role("user"), Content: "hi"},
		{Role: agentkit.Role("assistant"), ToolCalls: []agentkit.ToolCall{{ID: "t1", Tool: "http_read", Args: `{"url":"x"}`}}},
		{Role: agentkit.Role("tool"), Content: "ok", ToolCallID: "t1", DurationMs: 42},
		{Role: agentkit.Role("assistant"), Content: "done", ToolCalls: []agentkit.ToolCall{}},
	}
	forest := [][]chat.ToolNode{
		{
			{ID: 1, Parent: 0, Tool: "code_run", Args: "{}", Result: "r", Err: "e", DurationMs: 7},
			{ID: 2, Parent: 1, Tool: "http_read"},
		},
		nil,
		{},
	}
	inflight := chatSnapshot("c1", messages, forest)
	inflight.InflightRunning = true
	inflight.InflightInput = "and bread"
	inflight.InflightEvents = []any{ChatToken{Type: "chat.token", ChatID: "c1", Frame: 0, Text: "a"}}

	configured := full
	configured.Settings = chat.Settings{Model: "deep", Effort: agentkit.EffortHigh}
	pictured := []agentkit.Message{{Role: agentkit.Role("user"), Content: "this?", Images: []agentkit.Image{
		{MIME: "image/png", Ref: "ab12", Data: []byte("never on the wire")},
	}}}
	pictureInflight := chatSnapshot("c3", pictured, nil)
	pictureInflight.InflightRunning = true
	pictureInflight.InflightImages = view.Images([]agentkit.Image{{MIME: "image/jpeg", Ref: "cd34"}})
	spoken := []agentkit.Message{{Role: agentkit.Role("user"), Content: "lights off", Audio: &agentkit.Audio{MIME: "audio/ogg", Ref: "ef56", DurationMs: 2400}}}
	voiceInflight := chatSnapshot("c4", spoken, nil)
	voiceInflight.InflightRunning = true
	voiceInflight.InflightInput = "and the heating"
	voiceInflight.InflightAudio = view.AudioOf(&agentkit.Audio{MIME: "audio/mp4", Ref: "ab78", DurationMs: 900})

	about := []agentkit.Message{{Role: agentkit.Role("user"), Content: "what goes in?", Context: "item: Shakshuka", ContextLabel: "Shakshuka"}}
	aboutInflight := chatSnapshot("c6", about, nil)
	aboutInflight.InflightRunning = true
	aboutInflight.InflightInput = "for four"
	aboutInflight.InflightContext = view.ContextOf("item: Shakshuka", "")

	devices := []auth.Device{
		{ID: "d1", Name: "phone", Class: auth.ClassApp, Platform: "ios", Added: shapeTime, LastUsed: shapeTime.Add(time.Hour)},
		{ID: "d2", Name: "hall", Added: shapeTime},
	}
	joins := []auth.PendingJoin{
		{JoinID: "j1", Name: "tablet", Platform: "android", Code: "123456"},
		{JoinID: "j2", Name: "device", Code: "654321"},
	}

	for _, tc := range []struct {
		name string
		msg  any
		want string
	}{
		{
			"auth.accounts", authAccounts("main", view.Accounts([]mcp.Account{{Server: "acme", Connected: true}, {Server: "zeta"}})),
			`{"type":"auth.accounts","ws":"main","accounts":[{"server":"acme","connected":true},{"server":"zeta","connected":false}]}`,
		},
		{
			"auth.accounts none", authAccounts("main", view.Accounts(nil)),
			`{"type":"auth.accounts","ws":"main","accounts":null}`,
		},
		{
			"auth.accounts empty", authAccounts("main", view.Accounts([]mcp.Account{})),
			`{"type":"auth.accounts","ws":"main","accounts":[]}`,
		},
		{
			"chat.activity", chatActivity("main", full),
			`{"type":"chat.activity","ws":"main","chat":{"id":"c1","name":"Groceries","source":"agent","agent":"shopper","created":"2026-03-01T09:30:00.123456789+01:00","updated":"2026-03-01T09:31:00.123456789+01:00","read":"2026-03-01T09:32:00.123456789+01:00","turns":3,"preview":"milk, eggs"}}`,
		},
		{
			"chat.activity bare", chatActivity("main", bare),
			`{"type":"chat.activity","ws":"main","chat":{"id":"c2","name":"","source":"user","created":"2026-03-01T09:30:00.123456789+01:00","updated":"2026-03-01T09:30:00.123456789+01:00","turns":0}}`,
		},
		{
			"chat.activity configured", chatActivity("main", configured),
			`{"type":"chat.activity","ws":"main","chat":{"id":"c1","name":"Groceries","source":"agent","agent":"shopper","created":"2026-03-01T09:30:00.123456789+01:00","updated":"2026-03-01T09:31:00.123456789+01:00","read":"2026-03-01T09:32:00.123456789+01:00","turns":3,"preview":"milk, eggs","model":"deep","effort":"high"}}`,
		},
		{
			"chat.configured", ChatConfigured{Type: "chat.configured", Ws: "main", Kind: "user", ID: "c1", Model: "deep", Effort: view.EffortLow},
			`{"type":"chat.configured","ws":"main","kind":"user","id":"c1","model":"deep","effort":"low"}`,
		},
		{
			"chat.configured default", ChatConfigured{Type: "chat.configured", Ws: "main", Kind: "user", ID: "c1"},
			`{"type":"chat.configured","ws":"main","kind":"user","id":"c1"}`,
		},
		{
			"chat.retry", ChatRetry{Cmd: "chat.retry", Ws: "main", Kind: "user", ID: "c1"},
			`{"cmd":"chat.retry","ws":"main","kind":"user","id":"c1"}`,
		},
		{
			"chat.retried", ChatRetried{Type: "chat.retried", ChatID: "c1"},
			`{"type":"chat.retried","chatId":"c1"}`,
		},
		{
			"chat.snapshot images", pictureInflight,
			`{"type":"chat.snapshot","id":"c3","messages":[{"role":"user","content":"this?","images":[{"ref":"ab12","mime":"image/png"}]}],"tools":[],"inflightRunning":true,"inflightImages":[{"ref":"cd34","mime":"image/jpeg"}]}`,
		},
		{
			"chat.snapshot voice notes", voiceInflight,
			`{"type":"chat.snapshot","id":"c4","messages":[{"role":"user","content":"lights off","audio":{"ref":"ef56","mime":"audio/ogg","durationMs":2400}}],"tools":[],"inflightRunning":true,"inflightInput":"and the heating","inflightAudio":{"ref":"ab78","mime":"audio/mp4","durationMs":900}}`,
		},
		{
			"chat.tool end with a block", mustChatEvent(t, agentkit.ToolEnd{Frame: 0, ID: 3, Tool: "show_chart", Args: "{}", Result: "shown: chart",
				Duration: 4 * time.Millisecond, Blocks: []agentkit.Block{{ID: "q7m2xa", Kind: "chart", Title: "Rain", Body: `{"mark":"bar"}`, Replaces: "k3f9qa"}}}),
			`{"type":"chat.tool","chatId":"c5","phase":"end","frame":0,"id":3,"tool":"show_chart","args":"{}","result":"shown: chart","durationMs":4,"blocks":[{"id":"q7m2xa","kind":"chart","title":"Rain","body":"{\"mark\":\"bar\"}","replaces":"k3f9qa"}]}`,
		},
		{
			"chat.snapshot blocks", chatSnapshot("c5", []agentkit.Message{{Role: agentkit.Role("user"), Content: "plot"}},
				[][]chat.ToolNode{{{ID: 1, Tool: "show_table", Blocks: []agentkit.Block{{Kind: "table", Body: `{"columns":["a"],"rows":[]}`}}}}}),
			`{"type":"chat.snapshot","id":"c5","messages":[{"role":"user","content":"plot"}],"tools":[[{"id":1,"parent":0,"tool":"show_table","blocks":[{"kind":"table","body":"{\"columns\":[\"a\"],\"rows\":[]}"}]}]]}`,
		},
		{
			"chat.snapshot context", aboutInflight,
			`{"type":"chat.snapshot","id":"c6","messages":[{"role":"user","content":"what goes in?","context":{"label":"Shakshuka","text":"item: Shakshuka"}}],"tools":[],"inflightRunning":true,"inflightInput":"for four","inflightContext":{"text":"item: Shakshuka"}}`,
		},
		{
			"chat.submit a voice note", ChatSubmit{Cmd: "chat.submit", Ws: "main", Kind: "user", ID: "c4", Audio: &VoiceNote{Ref: "ab78", DurationMs: 900}},
			`{"cmd":"chat.submit","ws":"main","kind":"user","text":"","id":"c4","audio":{"ref":"ab78","durationMs":900}}`,
		},
		{
			"attachment a recording", view.Attachment{Ref: "ab78", MIME: "audio/mp4", Size: 5120, Transcript: "and the heating"},
			`{"ref":"ab78","mime":"audio/mp4","size":5120,"transcript":"and the heating"}`,
		},
		{
			"chat.list", chatListResult("main", "agent", view.ChatsOf([]chat.Meta{full, bare})),
			`{"type":"chat.list","ws":"main","kind":"agent","chats":[{"id":"c1","name":"Groceries","source":"agent","agent":"shopper","created":"2026-03-01T09:30:00.123456789+01:00","updated":"2026-03-01T09:31:00.123456789+01:00","read":"2026-03-01T09:32:00.123456789+01:00","turns":3,"preview":"milk, eggs"},{"id":"c2","name":"","source":"user","created":"2026-03-01T09:30:00.123456789+01:00","updated":"2026-03-01T09:30:00.123456789+01:00","turns":0}]}`,
		},
		{
			"chat.list none", chatListResult("main", "", view.ChatsOf(nil)),
			`{"type":"chat.list","ws":"main","chats":null}`,
		},
		{
			"chat.list empty", chatListResult("main", "user", view.ChatsOf([]chat.Meta{})),
			`{"type":"chat.list","ws":"main","kind":"user","chats":[]}`,
		},
		{
			"chat.snapshot", chatSnapshot("c1", messages, forest),
			`{"type":"chat.snapshot","id":"c1","messages":[{"role":"user","content":"hi"},{"role":"assistant","toolCalls":[{"id":"t1","tool":"http_read","args":"{\"url\":\"x\"}"}]},{"role":"tool","content":"ok","toolCallID":"t1","durationMs":42},{"role":"assistant","content":"done"}],"tools":[[{"id":1,"parent":0,"tool":"code_run","args":"{}","result":"r","err":"e","durationMs":7},{"id":2,"parent":1,"tool":"http_read"}],null,[]]}`,
		},
		{
			"chat.snapshot inflight", inflight,
			`{"type":"chat.snapshot","id":"c1","messages":[{"role":"user","content":"hi"},{"role":"assistant","toolCalls":[{"id":"t1","tool":"http_read","args":"{\"url\":\"x\"}"}]},{"role":"tool","content":"ok","toolCallID":"t1","durationMs":42},{"role":"assistant","content":"done"}],"tools":[[{"id":1,"parent":0,"tool":"code_run","args":"{}","result":"r","err":"e","durationMs":7},{"id":2,"parent":1,"tool":"http_read"}],null,[]],"inflightRunning":true,"inflightInput":"and bread","inflightEvents":[{"type":"chat.token","chatId":"c1","frame":0,"text":"a"}]}`,
		},
		{
			"chat.snapshot empty", chatSnapshot("c2", nil, nil),
			`{"type":"chat.snapshot","id":"c2","messages":[],"tools":[]}`,
		},
		{
			"device.list", deviceList(view.DevicesOf(devices), "d1"),
			`{"type":"device.list","devices":[{"id":"d1","name":"phone","class":"app","platform":"ios","added":"2026-03-01T09:30:00.123456789+01:00","lastUsed":"2026-03-01T10:30:00.123456789+01:00"},{"id":"d2","name":"hall","added":"2026-03-01T09:30:00.123456789+01:00"}],"self":"d1"}`,
		},
		{
			"device.list broadcast", deviceList(view.DevicesOf(devices[:1]), ""),
			`{"type":"device.list","devices":[{"id":"d1","name":"phone","class":"app","platform":"ios","added":"2026-03-01T09:30:00.123456789+01:00","lastUsed":"2026-03-01T10:30:00.123456789+01:00"}],"self":""}`,
		},
		{
			"device.list none", deviceList(view.DevicesOf(nil), ""),
			`{"type":"device.list","devices":null,"self":""}`,
		},
		{
			"device.list empty", deviceList(view.DevicesOf([]auth.Device{}), "d1"),
			`{"type":"device.list","devices":[],"self":"d1"}`,
		},
		{
			"join.list", joinList(view.JoinsOf(joins)),
			`{"type":"join.list","joins":[{"joinId":"j1","name":"tablet","platform":"android","code":"123456"},{"joinId":"j2","name":"device","code":"654321"}]}`,
		},
		{
			"join.list empty", joinList(view.JoinsOf([]auth.PendingJoin{})),
			`{"type":"join.list","joins":[]}`,
		},
		{
			"join.list none", joinList(view.JoinsOf(nil)),
			`{"type":"join.list","joins":null}`,
		},
		{
			"skill.list", SkillList{Type: "skill.list", Ws: "main", Items: []view.Skill{
				{Name: "deploy", Folder: "ops", Description: "ship it", Enabled: true, Bytes: 42, PartOf: "ops"},
				{Name: "plain", Folder: "plain"},
			}},
			`{"type":"skill.list","ws":"main","items":[{"name":"deploy","folder":"ops","description":"ship it","enabled":true,"bytes":42,"partOf":"ops"},{"name":"plain","folder":"plain","enabled":false,"bytes":0}]}`,
		},
		{
			"mcp.list", MCPList{Type: "mcp.list", Ws: "main", Items: []view.MCPServer{
				{Name: "acme", URL: "https://acme", State: view.MCPStateFailed, Note: "refused", Auth: view.MCPAuthToken, NeedsCredential: true},
				{Name: "up", URL: "https://up", State: view.MCPStateConnected, Tools: 3, Auth: view.MCPAuthSecret, Secret: "vault/up"},
			}},
			`{"type":"mcp.list","ws":"main","items":[{"name":"acme","url":"https://acme","state":"failed","tools":0,"note":"refused","auth":"token","needsCredential":true},{"name":"up","url":"https://up","state":"connected","tools":3,"auth":"secret","secret":"vault/up"}]}`,
		},
		{
			"plugin.list", PluginList{Type: "plugin.list", Ws: "main", Items: []view.Plugin{{Name: "weather", Tools: 2}}},
			`{"type":"plugin.list","ws":"main","items":[{"name":"weather","tools":2}]}`,
		},
		{
			"grant.list", GrantList{Type: "grant.list", Ws: "main", Items: []view.Grant{
				{Node: "builtin/http_read", Target: "*.example.com", Cell: "allow", Source: "answer in chat c1"},
				{Node: "mcp/portainer/deploy_stack", Chat: "c2", Cell: "allow", Until: "2026-11-29T12:00:00Z", Source: "answer in chat c2"},
			}},
			`{"type":"grant.list","ws":"main","items":[{"node":"builtin/http_read","target":"*.example.com","cell":"allow","source":"answer in chat c1"},{"node":"mcp/portainer/deploy_stack","chat":"c2","cell":"allow","until":"2026-11-29T12:00:00Z","source":"answer in chat c2"}]}`,
		},
		{
			"sshhost.list", SSHHostList{Type: "sshhost.list", Ws: "main", Items: []view.SSHHost{
				{Host: "fw.example", Type: "ssh-ed25519", Fingerprint: "SHA256:abc", Added: "2026-11-29T10:00:00Z", By: "chat:c1"},
				{Host: "nas.example:2222", Type: "ssh-rsa", Fingerprint: "SHA256:def", Added: "2026-11-29T11:00:00Z"},
			}, Keys: []view.SSHKey{{Alias: "vault/fw-admin", Source: "vault", Logins: []string{"admin@fw.example"}}}},
			`{"type":"sshhost.list","ws":"main","items":[{"host":"fw.example","type":"ssh-ed25519","fingerprint":"SHA256:abc","added":"2026-11-29T10:00:00Z","by":"chat:c1"},{"host":"nas.example:2222","type":"ssh-rsa","fingerprint":"SHA256:def","added":"2026-11-29T11:00:00Z"}],"keys":[{"alias":"vault/fw-admin","source":"vault","logins":["admin@fw.example"]}]}`,
		},
		{
			"agent.list", AgentList{Type: "agent.list", Ws: "main", Agents: []view.Agent{
				{Name: "daily", Description: "news", When: "0 6 * * *", Tools: []string{"http"}, Asks: true, Pending: []string{"http_write"}, Model: "quick", Effort: "low", BudgetMs: 60000},
				{Name: "bare"},
			}},
			`{"type":"agent.list","ws":"main","agents":[{"name":"daily","description":"news","when":"0 6 * * *","tools":["http"],"asks":true,"pending":["http_write"],"model":"quick","effort":"low","budgetMs":60000},{"name":"bare","asks":false}]}`,
		},
		{
			"work.item", WorkGot{Type: "work.item", Ws: "main", Item: view.WorkItem{
				ID: "w-1", Title: "mail_send · alice@example.com", Type: "draft", Status: view.WorkWaiting, Assignee: "owner", By: "agent:mail",
				Chat:        &view.WorkLink{ID: "r1", Run: true},
				Attachments: []view.WorkAttachment{}, History: []view.WorkChange{{At: time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC), Status: view.WorkWaiting}},
				Call:    &view.WorkCall{Tool: "mail_send", Args: `{"to":["alice@example.com"]}`, Kind: "mail.send", Target: "alice@example.com", Holder: "agent:mail", Run: "r1"},
				Created: time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC), Updated: time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC),
			}},
			`{"type":"work.item","ws":"main","item":{"id":"w-1","title":"mail_send · alice@example.com","type":"draft","status":"waiting","assignee":"owner","by":"agent:mail","chat":{"id":"r1","run":true},"attachments":[],"call":{"tool":"mail_send","args":"{\"to\":[\"alice@example.com\"]}","kind":"mail.send","target":"alice@example.com","holder":"agent:mail","run":"r1"},"created":"2026-03-01T06:00:00Z","updated":"2026-03-01T06:00:00Z","history":[{"at":"2026-03-01T06:00:00Z","status":"waiting"}]}}`,
		},
		{
			"work.revisions", WorkRevisions{Type: "work.revisions", Ws: "main", ID: "w-1", Revisions: []view.WorkRevision{{
				Rev: 2, At: time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC), By: "chat:c1", ByLabel: "Assistant", Note: "made it vegan",
				Summary: "Ingredients", Current: true,
				Changes: []view.WorkFieldChange{{Field: "data/ingredients", Label: "Ingredients", Old: "milk", New: "oat milk"}},
				Item: view.WorkItem{
					ID: "w-1", Title: "Pancakes", Type: "recipe", Data: json.RawMessage(`{"ingredients":[{"text":"oat milk"}]}`),
					Attachments: []view.WorkAttachment{}, History: []view.WorkChange{},
					Created: time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC), Updated: time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC),
				},
			}}},
			`{"type":"work.revisions","ws":"main","id":"w-1","revisions":[{"rev":2,"at":"2026-03-01T07:00:00Z","by":"chat:c1","byLabel":"Assistant","note":"made it vegan","summary":"Ingredients","current":true,"changes":[{"field":"data/ingredients","label":"Ingredients","old":"milk","new":"oat milk"}],"item":{"id":"w-1","title":"Pancakes","type":"recipe","data":{"ingredients":[{"text":"oat milk"}]},"attachments":[],"created":"2026-03-01T06:00:00Z","updated":"2026-03-01T07:00:00Z","history":[]}}]}`,
		},
		{
			"work.changed", WorkChanged{Type: "work.changed", Ws: "main"},
			`{"type":"work.changed","ws":"main"}`,
		},
		{
			"workspace.list", WorkspaceList{Type: "workspace.list", Items: []view.Workspace{{Name: "main", Title: "Home", Default: true}, {Name: "work", Title: "work"}}},
			`{"type":"workspace.list","items":[{"name":"main","title":"Home","default":true},{"name":"work","title":"work"}]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.msg)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("wire changed\n got: %s\nwant: %s", got, tc.want)
			}
		})
	}
}

// mcp.add is read the other way: the app writes it (MCPAddCmd), and a declaration with an OAuth
// block is what a hand-written client or a later form sends. The field names it is read by are the
// protocol as much as anything the daemon writes.
func TestWireShape_MCPAdd(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want mcp.Server
	}{
		{
			"oauth",
			`{"cmd":"mcp.add","ws":"main","name":"acme","url":"https://acme.example/mcp","auth":"oauth",` +
				`"oauth":{"auth_url":"https://acme.example/a","token_url":"https://acme.example/t","client_id":"id","client_secret":"s","scopes":["read","write"]}}`,
			mcp.Server{Name: "acme", URL: "https://acme.example/mcp", Auth: "oauth", OAuth: &mcp.OAuthDecl{
				AuthURL: "https://acme.example/a", TokenURL: "https://acme.example/t",
				ClientID: "id", ClientSecret: "s", Scopes: []string{"read", "write"},
			}},
		},
		{
			"plain",
			`{"cmd":"mcp.add","ws":"main","name":"pub","url":"https://pub.example/mcp"}`,
			mcp.Server{Name: "pub", URL: "https://pub.example/mcp"},
		},
		{
			"null oauth",
			`{"cmd":"mcp.add","ws":"main","name":"pub","url":"https://pub.example/mcp","auth":"token","oauth":null}`,
			mcp.Server{Name: "pub", URL: "https://pub.example/mcp", Auth: "token"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m MCPAddCmd
			if err := json.Unmarshal([]byte(tc.in), &m); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if got := m.server(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("server = %+v (oauth %+v), want %+v (oauth %+v)", got, got.OAuth, tc.want, tc.want.OAuth)
			}
		})
	}
}

// POST /devices names the class it enrols by its string, the one the registry stores.
func TestWireShape_EnrolNamesTheClass(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	app, err := s.Mint("phone", auth.ClassApp)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/devices", strings.NewReader(`{"name":"hall","class":"appliance"}`))
	req.Header.Set("Authorization", "Bearer "+app)
	rec := httptest.NewRecorder()
	handleEnrol(rec, req, s, slog.New(slog.DiscardHandler))
	if rec.Code != http.StatusOK {
		t.Fatalf("enrol: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Bearer string `json:"bearer"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Bearer == "" {
		t.Fatalf("no bearer in %s", rec.Body)
	}
	dev, ok := s.Lookup(out.Bearer)
	if !ok || dev.Class != auth.ClassAppliance || dev.Name != "hall" {
		t.Errorf("enrolled %+v, %v; want an appliance named hall", dev, ok)
	}
}

// The roster has no field for a device's secrets, so even a record that still carries them — one
// that did not come through auth.Store.List — cannot put them on the wire.
func TestWireShape_RosterCarriesNoSecrets(t *testing.T) {
	got, err := json.Marshal(deviceList(view.DevicesOf([]auth.Device{{
		ID: "d1", Name: "phone", Class: auth.ClassApp, Added: shapeTime,
		BearerHash: "hash-of-the-bearer", PushToken: "apns-token",
	}}), "d1"))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, leak := range []string{"bearerHash", "hash-of-the-bearer", "pushToken", "apns-token"} {
		if strings.Contains(string(got), leak) {
			t.Errorf("the roster carries %q: %s", leak, got)
		}
	}
}

// mustChatEvent is the wire form of one event of chat c5, as the daemon broadcasts it.
func mustChatEvent(t *testing.T, ev agentkit.Event) any {
	t.Helper()
	wire, ok := chatEvent("c5", ev)
	if !ok {
		t.Fatalf("chatEvent(%T) has no wire form", ev)
	}
	return wire
}

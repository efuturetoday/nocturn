package workspace

import (
	"context"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/ssh/sshtest"
	"github.com/efuturetoday/nocturn/internal/sshgate"
	"github.com/efuturetoday/nocturn/internal/work"
)

// sshDraft is an ssh_exec of "echo hi" that agent:ops, which asks for the command and the key, parked
// at the command's ask, as the draft shows it to the owner, with more asks if given.
func sshDraft(t *testing.T, w *Workspace, addr string, more ...work.Ask) work.Item {
	t.Helper()
	ops := permtree.Agent("ops")
	for _, r := range []permtree.Rule{
		{Node: "builtin/ssh_exec", Target: "*", Holder: ops, Cell: permtree.Ask, Source: permtree.SourceOwner},
		{Node: "secret/firewall-admin", Holder: ops, Cell: permtree.Ask, Source: permtree.SourceOwner},
	} {
		if err := w.perms.set(r); err != nil {
			t.Fatal(err)
		}
	}
	at, err := sshgate.ParseEndpoint(addr)
	if err != nil {
		t.Fatal(err)
	}
	at.User = "admin"
	argv, err := sshgate.Parse("echo hi")
	if err != nil {
		t.Fatal(err)
	}
	asked := work.Ask{Kind: sshgate.Kind, Target: sshgate.Target(at, argv)}
	d, err := w.work.Create(work.Item{
		Title: "ssh_exec · " + asked.Target, Type: work.TypeDraft, Status: work.StatusWaiting, Assignee: work.Owner, By: string(ops),
		Call: &work.Call{Tool: ssh.ExecTool, Args: sshArgs(addr, "echo hi"), Kind: asked.Kind, Target: asked.Target,
			Holder: string(ops), Run: "r1", Asks: append([]work.Ask{asked}, more...)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// hostKeyAsk is the question about srv's key, as ssh_exec asks it.
func hostKeyAsk(addr string, srv *sshtest.Server) work.Ask {
	hk := ssh.HostKeyOf(addr, srv.HostKey())
	return work.Ask{Kind: sshgate.HostKeyKind, Target: sshgate.HostKeyTarget(addr, hk.Type, hk.Fingerprint)}
}

// The owner approved an agent's ssh_exec at its command's ask. Running it reaches a host nobody
// trusted yet: the draft never showed its key, and a host key is a confirmation no draft answers, so
// it is asked of a person, live, as is the use of the key, which the draft did not show either.
func TestAnswerWork_AnApprovedSSHCallStillAsksAboutAnUnknownHostsKey(t *testing.T) {
	appr := &recorder{}
	w, srv, addr := sshWorkspace(t, appr)
	d := sshDraft(t, w, addr)

	got, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.Approve})
	if err != nil {
		t.Fatal(err)
	}
	if kinds := appr.kinds(); !slices.Equal(kinds, []string{sshgate.HostKeyKind, secret.UseKind}) {
		t.Fatalf("asked %v, want the host key and the key's use asked of a person", kinds)
	}
	if got.Status != work.StatusDone || len(srv.Ran()) != 1 {
		t.Fatalf("answered = %+v / %+v; the server ran %q", got, got.Call, srv.Ran())
	}
	if hosts, _ := w.SSHHosts(); len(hosts) != 1 || hosts[0].Host != addr || hosts[0].By != "agent:ops" {
		t.Fatalf("trusted %+v", hosts)
	}
}

// Even a draft that names the host's key does not answer it: a confirmation is a person's, live. One
// refused trusts nothing and runs nothing.
func TestAnswerWork_ADraftNeverAnswersAConfirmation(t *testing.T) {
	appr := &recorder{deny: map[string]bool{sshgate.HostKeyKind: true}}
	w, srv, addr := sshWorkspace(t, appr)
	d := sshDraft(t, w, addr, hostKeyAsk(addr, srv))

	got, err := w.AnswerWork(context.Background(), d.ID, work.Answer{Action: work.Approve})
	if err != nil {
		t.Fatal(err)
	}
	if kinds := appr.kinds(); !slices.Equal(kinds, []string{sshgate.HostKeyKind}) {
		t.Fatalf("asked %v, want the host key", kinds)
	}
	if got.Status != work.StatusDropped || got.Call.Err == "" || len(srv.Ran()) != 0 {
		t.Fatalf("a key refused live still ran: %+v / %+v", got, got.Call)
	}
	if hosts, _ := w.SSHHosts(); len(hosts) != 0 {
		t.Fatalf("trusted %+v", hosts)
	}
}

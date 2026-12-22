package k8stools

import (
	"context"
	"strings"
	"testing"
)

type fakeRunner struct{ calls [][]string }

func (f *fakeRunner) Run(_ context.Context, args ...string) (string, int, error) {
	f.calls = append(f.calls, args)
	return "password=hunter2", 0, nil
}

func TestFlagLikeNamesNeverReachKubectl(t *testing.T) {
	f := &fakeRunner{}
	h := New(f, &Config{Namespace: "incident-lab", Kinds: DefaultKinds})
	ctx := context.Background()
	for _, bad := range []string{"-A", "--all-namespaces", "--namespace=kube-system", "a b", "../x"} {
		for name, call := range map[string]func() (bool, error){
			"get": func() (bool, error) {
				r, _, err := h.get(ctx, nil, getIn{Kind: "pod", Name: bad})
				return r.IsError, err
			},
			"describe": func() (bool, error) {
				r, _, err := h.describe(ctx, nil, describeIn{Kind: "pod", Name: bad})
				return r.IsError, err
			},
			"logs": func() (bool, error) {
				r, _, err := h.logs(ctx, nil, logsIn{Pod: bad})
				return r.IsError, err
			},
			"logs container": func() (bool, error) {
				r, _, err := h.logs(ctx, nil, logsIn{Pod: "web", Container: bad})
				return r.IsError, err
			},
		} {
			if isErr, err := call(); err != nil || !isErr {
				t.Errorf("%s accepted %q", name, bad)
			}
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("kubectl was called: %v", f.calls)
	}
}

func TestSecretKindRejected(t *testing.T) {
	f := &fakeRunner{}
	h := New(f, &Config{Namespace: "incident-lab", Kinds: DefaultKinds})
	r, _, err := h.get(context.Background(), nil, getIn{Kind: "secret"})
	if err != nil || !r.IsError || len(f.calls) != 0 {
		t.Fatal("secrets must not be readable")
	}
}

func TestNamespaceIsFixedAndOutputRedacted(t *testing.T) {
	f := &fakeRunner{}
	h := New(f, &Config{Namespace: "incident-lab", Kinds: DefaultKinds})
	r, _, err := h.logs(context.Background(), nil, logsIn{Pod: "web"})
	if err != nil || r.IsError {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls[0], " "); !strings.Contains(got, "-n incident-lab") {
		t.Fatalf("args: %s", got)
	}
	if out := Redact("password=hunter2"); strings.Contains(out, "hunter2") {
		t.Fatalf("not redacted: %s", out)
	}
}

package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"golang.org/x/crypto/ssh"
)

// Agents and the key manager: a host that logs in with a managed key runs
// an agent's command with the key from the credential store, with no
// prompt; list_hosts and list_keys name the key and never give it; and
// add_host takes a key by name.
func TestMCPManagedKeys(t *testing.T) {
	a, p, _, _, srv := runApp(t)
	path, keyData, pub := testKeyFile(t, sshtest.KeySpec{Kind: "ed25519", Passphrase: "deploy-pp"}, "deploy")
	srv.AcceptKey(pub)
	k := importTestKey(t, a, p, path, "deploy-pp")
	os.Remove(path) // the managed key needs no file
	h := &config.Host{ID: config.NewHostID(), Name: "build-1", Addr: srv.Host, Port: srv.Port, User: "ci",
		Auth: config.AuthKey, KeyID: k.ID, KeyFingerprint: k.Fingerprint, NoMonitor: true}
	a.hosts.Add(h)

	text, isErr := callApproved(t, a, p, "claude-code", "run_command", `{"hosts":["build-1"],"command":"echo via-managed-key"}`, locales.McpAllowOnce())
	if isErr || !strings.Contains(text, `via-managed-key\n`) || a.pwOpen {
		t.Fatalf("run: %s (prompt %v)", text, a.pwOpen)
	}
	if logins := srv.KeyLogins(); len(logins) == 0 || logins[len(logins)-1] != ssh.FingerprintSHA256(pub) {
		t.Errorf("key logins %v", logins)
	}

	var all strings.Builder
	text, _ = callApproved(t, a, p, "claude-code", "get_host", `{"host":"build-1"}`, locales.McpAllowOnce())
	all.WriteString(text)
	if !strings.Contains(text, fmt.Sprintf(`"key": %q`, k.Name)) || strings.Contains(text, `"keyFile"`) {
		t.Errorf("get_host: %s", text)
	}
	text, _ = callApproved(t, a, p, "claude-code", "list_keys", `{}`, locales.McpAllowOnce())
	all.WriteString(text)
	if !strings.Contains(text, k.Fingerprint) || !strings.Contains(text, `"hosts": 1`) {
		t.Errorf("list_keys: %s", text)
	}
	text, _ = callApproved(t, a, p, "claude-code", "export_ssh_config", `{"hosts":["build-1"]}`, locales.McpAllowOnce())
	all.WriteString(text)
	if strings.Contains(text, "IdentityFile") {
		t.Errorf("export points at a file a managed key does not have: %s", text)
	}

	// add_host with the key by name; an unknown name fails before asking.
	text, isErr = callApproved(t, a, p, "claude-code", "add_host",
		fmt.Sprintf(`{"name":"build-2","address":%q,"port":%d,"user":"ci","auth":"key","key":%q}`, srv.Host, srv.Port, strings.ToUpper(k.Name)), locales.McpAllowOnce())
	all.WriteString(text)
	if isErr {
		t.Fatalf("add_host: %s", text)
	}
	added := a.hosts.Live()[len(a.hosts.Live())-1]
	if added.Name != "build-2" || added.KeyID != k.ID || added.KeyFingerprint != k.Fingerprint || added.KeyPath != "" {
		t.Errorf("added %+v", added)
	}
	if text, isErr := callApproved(t, a, p, "claude-code", "add_host", `{"address":"x","user":"u","auth":"key","key":"nope"}`, locales.McpAllowOnce()); !isErr || !strings.Contains(text, "no key named") {
		t.Errorf("unknown key: %s", text)
	}
	text, _ = callApproved(t, a, p, "claude-code", "run_command", `{"hosts":["build-2"],"command":"echo second"}`, locales.McpAllowOnce())
	if !strings.Contains(text, `second\n`) {
		t.Errorf("run on the added host: %s", text)
	}

	// Nothing secret in any reply, nor in the log.
	b, _ := json.Marshal(a.activityLog().For(h.ID, 0))
	for _, secret := range []string{string(keyData), "deploy-pp", "PRIVATE KEY"} {
		if strings.Contains(all.String(), secret) || strings.Contains(string(b), secret) {
			t.Errorf("a secret went to the agent: %.20q", secret)
		}
	}
}

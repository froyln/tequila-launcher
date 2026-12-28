package auth

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

// fakeKeychain is a Secret Service with room for one item.
type fakeKeychain struct {
	value []byte
	who   map[string]string
}

func (f *fakeKeychain) OpenSession(string, dbus.Variant) (dbus.Variant, dbus.ObjectPath, *dbus.Error) {
	return dbus.MakeVariant(""), "/session", nil
}

func (f *fakeKeychain) Unlock(p []dbus.ObjectPath) ([]dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	return p, "/", nil
}

func (f *fakeKeychain) SearchItems(who map[string]string) (open, locked []dbus.ObjectPath, err *dbus.Error) {
	if f.value != nil && who["account"] == f.who["account"] {
		open = append(open, "/item")
	}
	return open, locked, nil
}

func (f *fakeKeychain) CreateItem(p map[string]dbus.Variant, s dbusSecret, _ bool) (dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	f.value, f.who = s.Value, p[secretsAPI+"Item.Attributes"].Value().(map[string]string)
	return "/item", "/", nil
}

func (f *fakeKeychain) GetSecret(session dbus.ObjectPath) (dbusSecret, *dbus.Error) {
	return dbusSecret{session, []byte{}, f.value, "text/plain"}, nil
}

func (f *fakeKeychain) Delete() (dbus.ObjectPath, *dbus.Error) {
	f.value = nil
	return "/", nil
}

// TestKeychain runs on a bus of its own, so the user's keychain is not touched.
func TestKeychain(t *testing.T) {
	// Without folders for services, as the bus would start the real keychain.
	config := filepath.Join(t.TempDir(), "bus.conf")
	if err := os.WriteFile(config, []byte(`<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen>
		<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow receive_sender="*"/><allow own="*"/></policy></busconfig>`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "dbus-daemon", "--config-file="+config, "--print-address", "--nofork")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip("needs dbus-daemon")
	}
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	if err := Save("beans", "x"); err != ErrNoKeychain {
		t.Fatalf("without a keychain: %v", err)
	}

	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	f := &fakeKeychain{}
	for path, api := range map[dbus.ObjectPath]string{secretsPath: "Service", secretsPath + "/aliases/default": "Collection", "/item": "Item"} {
		if err := bus.Export(f, path, secretsAPI+api); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bus.RequestName(secretsName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	if err := Save("beans", "the secret"); err != nil {
		t.Fatal(err)
	}
	if got, err := Load("beans"); err != nil || got != "the secret" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := Load("somebody else"); err == nil {
		t.Error("got the secret of another account")
	}
	if err := Forget("beans"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load("beans"); err == nil {
		t.Error("the secret is still there")
	}
}

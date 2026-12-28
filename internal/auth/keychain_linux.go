package auth

import (
	"errors"
	"time"

	"github.com/godbus/dbus/v5"
)

// The Secret Service, which GNOME Keyring, KWallet and KeePassXC offer.
const (
	secretsName = "org.freedesktop.secrets"
	secretsAPI  = "org.freedesktop.Secret."
	secretsPath = dbus.ObjectPath("/org/freedesktop/secrets")
	promptTime  = 2 * time.Minute
)

type dbusSecret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

type vault struct {
	bus     *dbus.Conn
	service dbus.BusObject
	session dbus.ObjectPath
}

func openVault() (*vault, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, ErrNoKeychain
	}
	v := &vault{bus: bus, service: bus.Object(secretsName, secretsPath)}
	var output dbus.Variant
	// The bus is private to the user, so the secret needs no further wrapping.
	if err := v.service.Call(secretsAPI+"Service.OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&output, &v.session); err != nil {
		bus.Close()
		return nil, ErrNoKeychain
	}
	return v, nil
}

func attributes(uuid string) map[string]string {
	return map[string]string{"service": service, "account": uuid}
}

// prompt lets the user answer a question of the keychain, such as its password.
func (v *vault) prompt(path dbus.ObjectPath) error {
	if path == "/" || path == "" {
		return nil
	}
	if err := v.bus.AddMatchSignal(dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(secretsAPI+"Prompt")); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 4)
	v.bus.Signal(signals)
	defer v.bus.RemoveSignal(signals)
	if err := v.bus.Object(secretsName, path).Call(secretsAPI+"Prompt.Prompt", 0, "").Err; err != nil {
		return err
	}
	limit := time.After(promptTime)
	for {
		select {
		case s := <-signals:
			if s == nil {
				return ErrNoKeychain
			}
			if s.Path == path && len(s.Body) > 0 {
				if dismissed, _ := s.Body[0].(bool); dismissed {
					return ErrNoKeychain
				}
				return nil
			}
		case <-limit:
			return ErrNoKeychain
		}
	}
}

func (v *vault) unlock(path dbus.ObjectPath) error {
	var open []dbus.ObjectPath
	var ask dbus.ObjectPath
	if err := v.service.Call(secretsAPI+"Service.Unlock", 0, []dbus.ObjectPath{path}).Store(&open, &ask); err != nil {
		return err
	}
	return v.prompt(ask)
}

func (v *vault) find(uuid string) (dbus.ObjectPath, error) {
	var open, locked []dbus.ObjectPath
	if err := v.service.Call(secretsAPI+"Service.SearchItems", 0, attributes(uuid)).Store(&open, &locked); err != nil {
		return "", err
	}
	if len(open) > 0 {
		return open[0], nil
	}
	if len(locked) > 0 {
		return locked[0], v.unlock(locked[0])
	}
	return "", errors.New("the keychain has nothing for this account")
}

func keep(uuid, secret string) error {
	v, err := openVault()
	if err != nil {
		return err
	}
	defer v.bus.Close()
	place := secretsPath + "/aliases/default"
	if err := v.unlock(place); err != nil {
		return err
	}
	var item, ask dbus.ObjectPath
	err = v.bus.Object(secretsName, place).Call(secretsAPI+"Collection.CreateItem", 0, map[string]dbus.Variant{
		secretsAPI + "Item.Label":      dbus.MakeVariant("Tequila-Launcher"),
		secretsAPI + "Item.Attributes": dbus.MakeVariant(attributes(uuid)),
	}, dbusSecret{v.session, []byte{}, []byte(secret), "text/plain"}, true).Store(&item, &ask)
	if err != nil {
		return err
	}
	return v.prompt(ask)
}

func look(uuid string) (string, error) {
	v, err := openVault()
	if err != nil {
		return "", err
	}
	defer v.bus.Close()
	item, err := v.find(uuid)
	if err != nil {
		return "", err
	}
	var s dbusSecret
	err = v.bus.Object(secretsName, item).Call(secretsAPI+"Item.GetSecret", 0, v.session).Store(&s)
	return string(s.Value), err
}

func forget(uuid string) error {
	v, err := openVault()
	if err != nil {
		return err
	}
	defer v.bus.Close()
	item, err := v.find(uuid)
	if err != nil {
		return err
	}
	var ask dbus.ObjectPath
	if err := v.bus.Object(secretsName, item).Call(secretsAPI+"Item.Delete", 0).Store(&ask); err != nil {
		return err
	}
	return v.prompt(ask)
}

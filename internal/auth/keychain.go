package auth

import "github.com/froyln/tequila-launcher/internal/lang"

// The name under which the system keeps the secret.
const service = "tequila-launcher"

// ErrNoKeychain means that there is no safe place for secrets. The launcher
// does not fall back to a file, which any program could read.
var ErrNoKeychain error = lang.Error("this system has no keychain that is open")

// Save puts the secret for an account into the system's keychain, Load gets it
// back and Forget removes it.
func Save(uuid, secret string) error   { return keep(uuid, secret) }
func Load(uuid string) (string, error) { return look(uuid) }
func Forget(uuid string) error         { return forget(uuid) }

//go:build !linux && !windows

package auth

import (
	"encoding/base64"
	"os/exec"
	"strings"
)

// The program that comes with macOS reads its orders from here, so that the
// secret does not show up in the list of processes.
func security(order string) (string, error) {
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(order + "\n")
	out, err := cmd.Output()
	if err != nil {
		return "", ErrNoKeychain
	}
	return strings.TrimSpace(string(out)), nil
}

func keep(uuid, secret string) error {
	_, err := security("add-generic-password -U -s " + service + " -a " + uuid + " -w " + base64.StdEncoding.EncodeToString([]byte(secret)))
	return err
}

func look(uuid string) (string, error) {
	out, err := security("find-generic-password -w -s " + service + " -a " + uuid)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(out)
	if err != nil || len(data) == 0 {
		return "", ErrNoKeychain
	}
	return string(data), nil
}

func forget(uuid string) error {
	_, err := security("delete-generic-password -s " + service + " -a " + uuid)
	return err
}

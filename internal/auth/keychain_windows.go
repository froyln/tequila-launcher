package auth

import (
	"syscall"
	"unsafe"
)

var (
	advapi     = syscall.NewLazyDLL("advapi32.dll")
	credWrite  = advapi.NewProc("CredWriteW")
	credRead   = advapi.NewProc("CredReadW")
	credDelete = advapi.NewProc("CredDeleteW")
	credFree   = advapi.NewProc("CredFree")
)

const (
	generic      = 1 // CRED_TYPE_GENERIC
	localMachine = 2 // CRED_PERSIST_LOCAL_MACHINE
)

// credential has the layout of CREDENTIALW.
type credential struct {
	flags, kind     uint32
	target, comment *uint16
	written         syscall.Filetime
	size            uint32
	blob            *byte
	persist         uint32
	attributeCount  uint32
	attributes      uintptr
	alias, user     *uint16
}

func target(uuid string) (*uint16, error) { return syscall.UTF16PtrFromString(service + "/" + uuid) }

func keep(uuid, secret string) error {
	name, err := target(uuid)
	if err != nil {
		return err
	}
	user, err := syscall.UTF16PtrFromString(uuid)
	if err != nil {
		return err
	}
	data := []byte(secret)
	c := credential{kind: generic, target: name, size: uint32(len(data)), blob: unsafe.SliceData(data), persist: localMachine, user: user}
	if ok, _, err := credWrite.Call(uintptr(unsafe.Pointer(&c)), 0); ok == 0 {
		return err
	}
	return nil
}

func look(uuid string) (string, error) {
	name, err := target(uuid)
	if err != nil {
		return "", err
	}
	var c *credential
	if ok, _, err := credRead.Call(uintptr(unsafe.Pointer(name)), generic, 0, uintptr(unsafe.Pointer(&c))); ok == 0 {
		return "", err
	}
	defer credFree.Call(uintptr(unsafe.Pointer(c)))
	return string(unsafe.Slice(c.blob, c.size)), nil
}

func forget(uuid string) error {
	name, err := target(uuid)
	if err != nil {
		return err
	}
	if ok, _, err := credDelete.Call(uintptr(unsafe.Pointer(name)), generic, 0); ok == 0 {
		return err
	}
	return nil
}

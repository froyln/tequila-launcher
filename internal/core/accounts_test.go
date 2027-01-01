package core

import "testing"

// An older settings file knows one account, which has to stay signed in.
func TestAccounts(t *testing.T) {
	d := Dir(t.TempDir())
	if err := WriteFile(d.settings(), []byte(`{"account":"Beans","accountID":"0123"}`)); err != nil {
		t.Fatal(err)
	}
	s, err := d.LoadSettings()
	if err != nil || len(s.Accounts) != 1 || s.Accounts[0] != (Account{"Beans", "0123"}) {
		t.Fatalf("loaded %+v, %v", s.Accounts, err)
	}
	s.AddAccount("Rice", "4567")
	s.AddAccount("Corn", "4567") // signed in again, under a new name
	if len(s.Accounts) != 2 || s.Account != "Corn" || s.Accounts[1].Name != "Corn" {
		t.Fatalf("%q of %+v", s.Account, s.Accounts)
	}
	s.RemoveAccount("4567")
	if s.AccountID != "0123" || s.Account != "Beans" || len(s.Accounts) != 1 {
		t.Fatalf("%q of %+v", s.Account, s.Accounts)
	}
	s.RemoveAccount("0123")
	if s.AccountID != "" || s.Account != "" || len(s.Accounts) != 0 {
		t.Fatalf("%q of %+v", s.Account, s.Accounts)
	}
}

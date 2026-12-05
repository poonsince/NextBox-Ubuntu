package app

import (
	"nextbox/internal/store"
	"testing"
)

func TestLinuxStateDisallowsGUIElevation(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.store = s
	st := a.GetState()
	if st.Platform.OS != "linux" || st.Platform.GUIElevation || st.Platform.AccountEncryption == "windows" {
		t.Fatalf("unsafe Linux capabilities: %+v", st.Platform)
	}
}

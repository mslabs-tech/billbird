package store

import (
	"path/filepath"
	"testing"
)

func TestUserRoles(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.CreateUser("chef", "h"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUserRole("stb", "h", "gast"); !isValidation(err) {
		t.Errorf("unbekannte Rolle: %v", err)
	}
	if err := st.CreateUserRole("stb", "h", RoleReader); err != nil {
		t.Fatal(err)
	}
	chef, _ := st.UserByName("chef")
	stb, _ := st.UserByName("stb")
	if chef.ReadOnly() || !stb.ReadOnly() || chef.Role != RoleAdmin {
		t.Errorf("Rollen: %+v %+v", chef, stb)
	}
	// der letzte Admin bleibt Admin
	if err := st.SetRole(chef.ID, RoleReader); !isValidation(err) {
		t.Errorf("letzter Admin zum Leser: %v", err)
	}
	if err := st.SetRole(stb.ID, RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRole(chef.ID, RoleReader); err != nil {
		t.Errorf("mit zweitem Admin: %v", err)
	}
	if err := st.SetRole(999, RoleAdmin); err != ErrNotFound {
		t.Errorf("unbekannter Benutzer: %v", err)
	}
	// die Datenbank lässt keine fremde Rolle zu, auch nicht direkt
	if _, err := st.db.Exec("UPDATE users SET role = 'root' WHERE id = ?", chef.ID); err == nil {
		t.Error("CHECK fehlt")
	}
	// leere Rolle gilt als Leser (sicher bei Fehlern)
	if (&User{}).ReadOnly() != true {
		t.Error("leere Rolle")
	}
	us, err := st.Users()
	if err != nil || len(us) != 2 || us[0].Username != "chef" || us[0].Role != RoleReader || us[1].Role != RoleAdmin {
		t.Errorf("Users: %+v %v", us, err)
	}
}

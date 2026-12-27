package service

import (
	"database/sql"
	"encoding/base64"
	"path/filepath"
	"testing"

	"github.com/lejianwen/rustdesk-api/v2/model"
	_ "github.com/mattn/go-sqlite3"
)

func makeHbbsDB(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "db_v2.sqlite3")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE peer (guid blob, id text, uuid blob, pk blob)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO peer (id, uuid) VALUES ('111', ?), ('222', ?), ('333', ?)`,
		[]byte(raw), []byte(raw), []byte("other-uuid")); err != nil {
		t.Fatal(err)
	}
	return path
}

func countHbbs(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM peer`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUnbindCleansAll(t *testing.T) {
	svc := setupCardTest(t)
	DB.AutoMigrate(&model.AddressBook{})
	raw := "984705cc-test-uuid"
	uuid := base64.StdEncoding.EncodeToString([]byte(raw))
	t.Setenv("HBBS_DB_PATH", makeHbbsDB(t, raw))

	u := &model.User{Username: "u1", Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 5}
	DB.Create(u)
	b := &model.DeviceBinding{UserId: u.Id, DeviceUuid: uuid, DeviceId: "164139514", Status: model.BindingStatusActive}
	DB.Create(b)
	DB.Create(&model.Peer{Id: "164139514", Uuid: uuid, UserId: u.Id})
	DB.Create(&model.UserToken{UserId: u.Id, DeviceUuid: uuid, Token: "tok"})
	DB.Create(&model.AddressBook{Id: "164139514", UserId: u.Id})
	DB.Create(&model.AddressBook{Id: "164139514", UserId: 999}) // 其它用户不删
	DB.Create(&model.AddressBook{Id: "other", UserId: u.Id})    // 其它设备不删

	if svc.BoundCount(u.Id) != 1 {
		t.Fatal("bound count before")
	}
	if err := svc.Unbind(b.Id); err != nil {
		t.Fatal(err)
	}
	var n int64
	DB.Model(&model.DeviceBinding{}).Count(&n)
	if n != 0 || svc.BoundCount(u.Id) != 0 {
		t.Fatalf("binding not cleared: %d", n)
	}
	DB.Model(&model.Peer{}).Where("uuid = ?", uuid).Count(&n)
	if n != 0 {
		t.Fatal("peer not cleared")
	}
	DB.Model(&model.UserToken{}).Where("device_uuid = ?", uuid).Count(&n)
	if n != 0 {
		t.Fatal("token not cleared")
	}
	DB.Model(&model.AddressBook{}).Where("user_id = ? and id = ?", u.Id, "164139514").Count(&n)
	if n != 0 {
		t.Fatal("address book entry not cleared")
	}
	DB.Model(&model.AddressBook{}).Count(&n)
	if n != 2 {
		t.Fatalf("other address entries touched: %d", n)
	}
	if got := countHbbs(t, HbbsDBPath()); got != 1 {
		t.Fatalf("hbbs rows left %d, want 1 (other uuid)", got)
	}
	DB.Model(&model.CardLog{}).Where("action = ?", "unbind").Count(&n)
	if n != 1 {
		t.Fatal("unbind audit log missing")
	}
	if err := svc.Unbind(99999); err == nil {
		t.Fatal("unbind nonexistent should error")
	}
}

func TestUnbindSharedUuidKeepsOther(t *testing.T) {
	svc := setupCardTest(t)
	DB.AutoMigrate(&model.AddressBook{})
	raw := "shared-uuid"
	uuid := base64.StdEncoding.EncodeToString([]byte(raw))
	t.Setenv("HBBS_DB_PATH", makeHbbsDB(t, raw))
	u1 := &model.User{Username: "a1", Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 5}
	u2 := &model.User{Username: "a2", Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 5}
	DB.Create(u1)
	DB.Create(u2)
	b1 := &model.DeviceBinding{UserId: u1.Id, DeviceUuid: uuid, DeviceId: "111", Status: model.BindingStatusActive}
	b2 := &model.DeviceBinding{UserId: u2.Id, DeviceUuid: uuid, DeviceId: "111", Status: model.BindingStatusActive}
	DB.Create(b1)
	DB.Create(b2)
	DB.Create(&model.Peer{Id: "111", Uuid: uuid, UserId: u2.Id})
	DB.Create(&model.UserToken{UserId: u2.Id, DeviceUuid: uuid, Token: "tok"})
	DB.Create(&model.AddressBook{Id: "111", UserId: u1.Id})
	DB.Create(&model.AddressBook{Id: "111", UserId: u2.Id})

	if err := svc.Unbind(b1.Id); err != nil {
		t.Fatal(err)
	}
	var n int64
	DB.Model(&model.DeviceBinding{}).Count(&n)
	if n != 1 || svc.BoundCount(u2.Id) != 1 {
		t.Fatal("other binding touched")
	}
	DB.Model(&model.Peer{}).Count(&n)
	if n != 1 {
		t.Fatal("peer should stay for other account")
	}
	DB.Model(&model.UserToken{}).Count(&n)
	if n != 1 {
		t.Fatal("token should stay")
	}
	DB.Model(&model.AddressBook{}).Where("user_id = ?", u2.Id).Count(&n)
	if n != 1 {
		t.Fatal("other user address entry touched")
	}
	if got := countHbbs(t, HbbsDBPath()); got != 3 {
		t.Fatalf("hbbs should stay, rows %d", got)
	}
}

func TestUnbindMissingHbbsDB(t *testing.T) {
	svc := setupCardTest(t)
	DB.AutoMigrate(&model.AddressBook{})
	t.Setenv("HBBS_DB_PATH", filepath.Join(t.TempDir(), "nonexistent.sqlite3"))
	u := &model.User{Username: "u9", Status: model.COMMON_STATUS_ENABLE, GroupId: 1, DeviceLimit: 5}
	DB.Create(u)
	b := &model.DeviceBinding{UserId: u.Id, DeviceUuid: "abc", DeviceId: "111", Status: model.BindingStatusActive}
	DB.Create(b)
	if err := svc.Unbind(b.Id); err != nil {
		t.Fatalf("missing hbbs db should not fail unbind: %v", err)
	}
}

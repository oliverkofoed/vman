package storage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"

	_ "modernc.org/sqlite"
)

// Open initializes the database and inventory cipher in an already locked,
// private machine directory. An existing database must have its original key.
func Open(dir string) (*sql.DB, cipher.AEAD, error) {
	keyPath := dir + "/master.key"
	key, e := os.ReadFile(keyPath)
	if os.IsNotExist(e) {
		if _, err := os.Stat(dir + "/vman.db"); !os.IsNotExist(err) {
			return nil, nil, errors.New("missing master.key")
		}
		key = make([]byte, 32)
		rand.Read(key)
		e = os.WriteFile(keyPath, key, 0600)
	}
	if e != nil {
		return nil, nil, e
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, nil, e
	}
	box, e := cipher.NewGCM(block)
	if e != nil {
		return nil, nil, e
	}
	db, e := sql.Open("sqlite", dir+"/vman.db")
	if e != nil {
		return nil, nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`PRAGMA temp_store=MEMORY;
 CREATE TABLE IF NOT EXISTS inventory(id INTEGER PRIMARY KEY,data BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS host_samples(step INTEGER, metric INTEGER, t INTEGER, total REAL, capacity REAL, parts BLOB, PRIMARY KEY(step,metric,t)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS samples(vm TEXT,t INTEGER,step INTEGER,cpu REAL,ram REAL,disk REAL,rx REAL,tx REAL,rd REAL,wr REAL, PRIMARY KEY(vm,step,t)) WITHOUT ROWID;`)
	if e != nil {
		db.Close()
		return nil, nil, e
	}
	return db, box, nil
}

package store

import (
	"archive/zip"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupIncludesLiveSQLiteAndMedia(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "dropshipper.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE messages(body TEXT); INSERT INTO messages VALUES ('mensaje de prueba')`); err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(dir, "media")
	if err = os.Mkdir(media, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(media, "nota.ogg"), []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := BackupData(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	files := map[string][]byte{}
	for _, entry := range z.File {
		f, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name], err = io.ReadAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if string(files["media/nota.ogg"]) != "audio" {
		t.Fatal("falta el audio")
	}
	restored := filepath.Join(dir, "restaurada.db")
	if err = os.WriteFile(restored, files["dropshipper.db"], 0600); err != nil {
		t.Fatal(err)
	}
	copyDB, err := sql.Open("sqlite", restored)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var body string
	if err = copyDB.QueryRow(`SELECT body FROM messages`).Scan(&body); err != nil || body != "mensaje de prueba" {
		t.Fatalf("copia ilegible: %q %v", body, err)
	}
}

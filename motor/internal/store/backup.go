package store

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

var ErrNoBackupSource = errors.New("no existe una base que respaldar")

// BackupData writes a local snapshot without opening the application or running migrations.
func BackupData(ctx context.Context, dir string) (string, error) {
	if _, err := os.Stat(filepath.Join(dir, "dropshipper.db")); errors.Is(err, os.ErrNotExist) {
		return "", ErrNoBackupSource
	} else if err != nil {
		return "", err
	}
	destination := filepath.Join(dir, "respaldos")
	if err := os.MkdirAll(destination, 0700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(destination, ".backup-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for _, name := range []string{"dropshipper.db", "whatsapp_web.db"} {
		source := filepath.Join(dir, name)
		if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
			if name == "dropshipper.db" {
				return "", err
			}
			continue
		} else if err != nil {
			return "", err
		}
		db, err := sql.Open("sqlite", source)
		if err != nil {
			return "", err
		}
		_, err = db.ExecContext(ctx, `VACUUM INTO ?`, filepath.Join(tmp, name))
		_ = db.Close()
		if err != nil {
			return "", err
		}
	}
	file, err := os.Create(filepath.Join(tmp, "respaldo.zip"))
	if err != nil {
		return "", err
	}
	archive := zip.NewWriter(file)
	add := func(path, name string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		w, err := archive.Create(filepath.ToSlash(name))
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		return err
	}
	writeErr := func() error {
		for _, name := range []string{"dropshipper.db", "whatsapp_web.db"} {
			path := filepath.Join(tmp, name)
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			if err := add(path, name); err != nil {
				return err
			}
		}
		media := filepath.Join(dir, "media")
		if _, err := os.Stat(media); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		return filepath.WalkDir(media, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			name, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			return add(path, name)
		})
	}()
	if err := errors.Join(writeErr, archive.Close(), file.Close()); err != nil {
		return "", err
	}
	output := filepath.Join(destination, "dropshipper-"+time.Now().UTC().Format("20060102-150405.000000000")+".zip")
	return output, os.Rename(filepath.Join(tmp, "respaldo.zip"), output)
}

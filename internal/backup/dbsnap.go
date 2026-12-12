package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"

	sqlitedrv "github.com/ncruces/go-sqlite3/driver"
)

func fileURI(path string) string {
	return "file:" + (&url.URL{Path: path}).EscapedPath()
}

// sqliteSnapshot writes a consistent copy of the live database to dst using
// SQLite's online backup API. Writers are not blocked for the duration; the
// copy reflects the database at a single point in time, including data still
// in the WAL.
func sqliteSnapshot(ctx context.Context, db *sql.DB, dst string) error {
	_ = os.Remove(dst)
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(dc any) error {
		c, ok := dc.(sqlitedrv.Conn)
		if !ok {
			return errors.New("database connection is not SQLite")
		}
		return c.Raw().Backup("main", fileURI(dst))
	})
}

// sqliteRestoreInto replaces the content of the live database with the
// SQLite file at src (the reverse online backup), without reopening it.
func sqliteRestoreInto(ctx context.Context, db *sql.DB, src string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(dc any) error {
		c, ok := dc.(sqlitedrv.Conn)
		if !ok {
			return errors.New("database connection is not SQLite")
		}
		return c.Raw().Restore("main", fileURI(src))
	})
}

// ErrNoPgTools is returned when pg_dump or pg_restore is not installed.
var ErrNoPgTools = errors.New("PostgreSQL backups need the pg_dump and pg_restore tools (install postgresql-client in the container or on the host); alternatively back up the database with your own tooling and use Crate backups with a SQLite database")

// pgCommand builds pg_dump/pg_restore with the password passed through the
// environment rather than the command line.
func pgCommand(ctx context.Context, tool, dbURL string, args ...string) (*exec.Cmd, error) {
	path, err := exec.LookPath(tool)
	if err != nil {
		return nil, ErrNoPgTools
	}
	u, err := url.Parse(dbURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	env := os.Environ()
	if u.User != nil {
		if pw, ok := u.User.Password(); ok {
			env = append(env, "PGPASSWORD="+pw)
		}
		u.User = url.User(u.User.Username())
	}
	cmd := exec.CommandContext(ctx, path, append([]string{"--dbname=" + u.String()}, args...)...)
	cmd.Env = env
	return cmd, nil
}

func runPg(cmd *exec.Cmd) error {
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 600 {
			msg = msg[len(msg)-600:]
		}
		return fmt.Errorf("%s: %w: %s", cmd.Path, err, msg)
	}
	return nil
}

// pgDump writes a custom-format dump of the database to out.
func pgDump(ctx context.Context, dbURL, out string) error {
	cmd, err := pgCommand(ctx, "pg_dump", dbURL, "--format=custom", "--no-owner", "--no-privileges", "--file="+out)
	if err != nil {
		return err
	}
	return runPg(cmd)
}

// pgRestore loads a dump, dropping existing objects first.
func pgRestore(ctx context.Context, dbURL, dump string) error {
	cmd, err := pgCommand(ctx, "pg_restore", dbURL, "--clean", "--if-exists", "--no-owner", "--no-privileges", "--exit-on-error", dump)
	if err != nil {
		return err
	}
	return runPg(cmd)
}

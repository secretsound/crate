// Package ftp is an optional scan-to-FTP server. It is off until enabled in
// settings. SMB is not served; scanners that only speak SMB should use the
// consume folder exported by the host.
package ftp

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"sync"

	"github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/credential"
	"github.com/crate-docs/crate/internal/store"
)

const maxBytes = 200 << 20

// Server is the optional FTP listener.
type Server struct {
	st  *store.Store
	ing *ingest.Service
	log *slog.Logger

	mu      sync.Mutex
	ftp     *ftpserver.FtpServer
	port    int
	public  string
	enabled bool
}

func New(st *store.Store, ing *ingest.Service, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{st: st, ing: ing, log: log}
}

// Listening reports whether the server is currently accepting connections.
func (s *Server) Listening() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ftp != nil
}

// Addr is the bound address, or empty when the server is stopped.
func (s *Server) Addr() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	ftp := s.ftp
	s.mu.Unlock()
	if ftp == nil {
		return ""
	}
	return ftp.Addr()
}

// Run applies the saved settings and stops the listener when ctx ends.
func (s *Server) Run(ctx context.Context) {
	if err := s.Reload(ctx); err != nil {
		s.log.Error("ftp start", "err", err)
	}
	<-ctx.Done()
	s.Stop()
}

// Reload starts, stops or restarts the listener to match settings.
func (s *Server) Reload(ctx context.Context) error {
	cfg, err := credential.LoadFTP(ctx, s.st)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !cfg.Enabled {
		s.stopLocked()
		s.enabled = false
		return nil
	}
	if s.ftp != nil && s.port == cfg.Port && s.public == cfg.PublicHost {
		return nil
	}
	s.stopLocked()
	d := &driver{
		st: s.st, ing: s.ing, log: s.log, ctx: ctx,
		addr:       joinAddr(cfg.Port),
		publicHost: cfg.PublicHost,
	}
	srv := ftpserver.NewFtpServer(d)
	if err := srv.Listen(); err != nil {
		return err
	}
	s.ftp = srv
	s.port = cfg.Port
	s.public = cfg.PublicHost
	s.enabled = true
	go func() {
		err := srv.Serve()
		if err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, ftpserver.ErrNotListening) {
			s.log.Error("ftp server stopped", "err", err)
		}
	}()
	s.log.Info("ftp listening", "addr", srv.Addr(), "port", cfg.Port)
	return nil
}

// StartListener serves on an already-bound listener. Tests use this so the
// port is known without touching settings.
func (s *Server) StartListener(ctx context.Context, ln net.Listener, publicHost string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	d := &driver{st: s.st, ing: s.ing, log: s.log, ctx: ctx, ln: ln, publicHost: publicHost}
	srv := ftpserver.NewFtpServer(d)
	if err := srv.Listen(); err != nil {
		return err
	}
	s.ftp = srv
	s.enabled = true
	go func() { _ = srv.Serve() }()
	return nil
}

// Stop closes the listener.
func (s *Server) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Server) stopLocked() {
	if s.ftp != nil {
		_ = s.ftp.Stop()
		s.ftp = nil
	}
}

func joinAddr(port int) string {
	return ":" + itoa(port)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

type driver struct {
	st         *store.Store
	ing        *ingest.Service
	log        *slog.Logger
	ctx        context.Context
	ln         net.Listener
	addr       string
	publicHost string
}

func (d *driver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		Listener:                 d.ln,
		ListenAddr:               d.addr,
		PublicHost:               d.publicHost,
		Banner:                   "Crate",
		PassiveTransferPortRange: &ftpserver.PortRange{Start: 50000, End: 50100},
		IdleTimeout:              300,
		ConnectionTimeout:        20,
		DisableActiveMode:        true,
		DefaultTransferType:      ftpserver.TransferTypeBinary,
	}, nil
}

func (d *driver) ClientConnected(ftpserver.ClientContext) (string, error) {
	return "Welcome to Crate", nil
}

func (d *driver) ClientDisconnected(ftpserver.ClientContext) {}

func (d *driver) AuthUser(_ ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	ctx := d.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	u, err := credential.Authenticate(ctx, d.st, user, pass, "")
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errors.New("invalid credentials")
	}
	id := u.ID
	mem := afero.NewMemMapFs()
	_ = mem.MkdirAll("/", 0o755)
	return &clientFS{Fs: mem, ing: d.ing, owner: &id, ctx: ctx}, nil
}

func (d *driver) GetTLSConfig() (*tls.Config, error) { return nil, nil }

type clientFS struct {
	afero.Fs
	ing   *ingest.Service
	owner *string
	ctx   context.Context
}

func (c *clientFS) ReadDir(string) ([]os.FileInfo, error) { return []os.FileInfo{}, nil }

func (c *clientFS) GetHandle(name string, flags int, _ int64) (ftpserver.FileTransfer, error) {
	if flags&os.O_WRONLY == 0 && flags&os.O_RDWR == 0 {
		return nil, os.ErrNotExist
	}
	base := path.Base(path.Clean("/" + name))
	if base == "" || base == "." || base == "/" {
		return nil, os.ErrInvalid
	}
	return &upload{name: base, buf: &bytes.Buffer{}, fs: c}, nil
}

type upload struct {
	name   string
	buf    *bytes.Buffer
	fs     *clientFS
	failed bool
	closed bool
}

func (u *upload) Read([]byte) (int, error) { return 0, io.EOF }

func (u *upload) Write(p []byte) (int, error) {
	if u.buf.Len()+len(p) > maxBytes {
		return 0, errors.New("file exceeds 200MB")
	}
	return u.buf.Write(p)
}

func (u *upload) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		if offset == 0 {
			u.buf.Reset()
			return 0, nil
		}
	case io.SeekCurrent, io.SeekEnd:
		if offset == 0 {
			return int64(u.buf.Len()), nil
		}
	}
	return 0, errors.New("seek not supported")
}

func (u *upload) Close() error {
	if u.closed {
		return nil
	}
	u.closed = true
	if u.failed || u.buf.Len() == 0 {
		return nil
	}
	ctx := u.fs.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := u.fs.ing.IngestReader(ctx, bytes.NewReader(u.buf.Bytes()), u.name, ingest.Options{
		Source: "ftp", SourceDetail: "FTP", OwnerID: u.fs.owner,
	})
	return err
}

func (u *upload) TransferError(error) { u.failed = true }

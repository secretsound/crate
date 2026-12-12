// Package cloud imports documents from cloud storage (Google Drive,
// OneDrive, Dropbox, Box, pCloud, WebDAV/Nextcloud, S3, SFTP) using rclone
// as an embedded library, and exposes configured remotes for reuse by
// backups and exports.
package cloud

import (
	"golang.org/x/oauth2"

	"github.com/rclone/rclone/fs/config/obscure"
)

// Field describes a provider setting shown in the connect wizard.
type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text, password, select, textarea, number
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	Default  string   `json:"default,omitempty"`
	Options  []string `json:"options,omitempty"`
	Help     string   `json:"help,omitempty"`
}

// Provider is a supported cloud storage service.
type Provider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Backend string `json:"backend"`
	OAuth   bool   `json:"oauth"`
	// BuiltinClient is true when rclone's shared app credentials can be used,
	// so users don't have to register their own OAuth app.
	BuiltinClient bool    `json:"builtinClient"`
	Fields        []Field `json:"fields"`

	oauth      *oauth2.Config
	builtin    *oauth2.Config
	authParams map[string]string
}

// rclone's shared OAuth app credentials, from the rclone backends (MIT
// licensed). They only accept rclone's localhost redirect URL, so Crate
// uses a paste-the-address flow with them.
const (
	rcloneRedirect          = "http://localhost:53682/"
	rcloneRedirectIP        = "http://127.0.0.1:53682/"
	oneDriveClientID        = "b15665d9-eda6-4092-8539-0eec376afd59"
	oneDriveEncryptedSecret = "_JUdzh3LnKNqSPcf4Wu5fgMFIQOI8glZu_akYgR8yf6egowNBg-R"
	dropboxClientID         = "5jcck7diasz0rqy"
	dropboxEncryptedSecret  = "fRS5vVLr2v6FbyXYnIgjwBuUAt0osq_QZTXAEcmZ7g"
	boxClientID             = "d0374ba6pgmaguie02ge15sv1mllndho"
	boxEncryptedSecret      = "sYbJYm99WB8jzeaLPU0OPDMJKIkZvD2qOn3SyEMfiJr03RdtDt3xcZEIudRhbIDL"
	pcloudClientID          = "DnONSzyJXpm"
	pcloudEncryptedSecret   = "ej1OIF39VOQQ0PXaSdK9ztkLw3tdLNscW2157TKNQdQKkICR4uU7aFg4eFM"
)

func reveal(s string) string {
	v, err := obscure.Reveal(s)
	if err != nil {
		return ""
	}
	return v
}

var (
	googleEndpoint = oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/auth", TokenURL: "https://oauth2.googleapis.com/token"}
	msEndpoint     = oauth2.Endpoint{AuthURL: "https://login.microsoftonline.com/common/oauth2/v2.0/authorize", TokenURL: "https://login.microsoftonline.com/common/oauth2/v2.0/token"}
	dropboxEP      = oauth2.Endpoint{AuthURL: "https://www.dropbox.com/oauth2/authorize", TokenURL: "https://api.dropboxapi.com/oauth2/token"}
	boxEP          = oauth2.Endpoint{AuthURL: "https://app.box.com/api/oauth2/authorize", TokenURL: "https://app.box.com/api/oauth2/token"}
	pcloudEP       = oauth2.Endpoint{AuthURL: "https://my.pcloud.com/oauth2/authorize", TokenURL: "https://api.pcloud.com/oauth2_token", AuthStyle: oauth2.AuthStyleInParams}

	oneDriveScopes = []string{"Files.Read", "Files.ReadWrite", "Files.Read.All", "Files.ReadWrite.All", "Sites.Read.All", "offline_access"}
	dropboxScopes  = []string{"files.metadata.write", "files.content.write", "files.content.read", "sharing.write", "account_info.read"}
)

var providers = []*Provider{
	{
		ID: "drive", Name: "Google Drive", Backend: "drive", OAuth: true,
		oauth:      &oauth2.Config{Endpoint: googleEndpoint, Scopes: []string{"https://www.googleapis.com/auth/drive"}},
		authParams: map[string]string{"access_type": "offline", "prompt": "consent"},
	},
	{
		ID: "onedrive", Name: "OneDrive", Backend: "onedrive", OAuth: true, BuiltinClient: true,
		oauth:   &oauth2.Config{Endpoint: msEndpoint, Scopes: oneDriveScopes},
		builtin: &oauth2.Config{Endpoint: msEndpoint, Scopes: oneDriveScopes, ClientID: oneDriveClientID, ClientSecret: reveal(oneDriveEncryptedSecret), RedirectURL: rcloneRedirect},
	},
	{
		ID: "dropbox", Name: "Dropbox", Backend: "dropbox", OAuth: true, BuiltinClient: true,
		oauth:      &oauth2.Config{Endpoint: dropboxEP, Scopes: dropboxScopes},
		builtin:    &oauth2.Config{Endpoint: dropboxEP, Scopes: dropboxScopes, ClientID: dropboxClientID, ClientSecret: reveal(dropboxEncryptedSecret), RedirectURL: rcloneRedirect},
		authParams: map[string]string{"token_access_type": "offline"},
	},
	{
		ID: "box", Name: "Box", Backend: "box", OAuth: true, BuiltinClient: true,
		oauth:   &oauth2.Config{Endpoint: boxEP},
		builtin: &oauth2.Config{Endpoint: boxEP, ClientID: boxClientID, ClientSecret: reveal(boxEncryptedSecret), RedirectURL: rcloneRedirectIP},
	},
	{
		ID: "pcloud", Name: "pCloud", Backend: "pcloud", OAuth: true, BuiltinClient: true,
		oauth:   &oauth2.Config{Endpoint: pcloudEP},
		builtin: &oauth2.Config{Endpoint: pcloudEP, ClientID: pcloudClientID, ClientSecret: reveal(pcloudEncryptedSecret), RedirectURL: rcloneRedirect},
	},
	{
		ID: "webdav", Name: "Nextcloud / WebDAV", Backend: "webdav",
		Fields: []Field{
			{Key: "url", Label: "Server URL", Type: "text", Required: true, Help: "Nextcloud: https://cloud.example.com/remote.php/dav/files/USERNAME/"},
			{Key: "vendor", Label: "Server type", Type: "select", Default: "nextcloud", Options: []string{"nextcloud", "owncloud", "sharepoint", "other"}},
			{Key: "user", Label: "Username", Type: "text"},
			{Key: "pass", Label: "Password or app password", Type: "password", Secret: true},
		},
	},
	{
		ID: "s3", Name: "S3-compatible storage", Backend: "s3",
		Fields: []Field{
			{Key: "provider", Label: "Provider", Type: "select", Default: "AWS", Options: []string{"AWS", "Minio", "Cloudflare", "Backblaze", "Wasabi", "DigitalOcean", "Other"}},
			{Key: "access_key_id", Label: "Access key ID", Type: "text", Required: true},
			{Key: "secret_access_key", Label: "Secret access key", Type: "password", Required: true, Secret: true},
			{Key: "region", Label: "Region", Type: "text"},
			{Key: "endpoint", Label: "Endpoint", Type: "text", Help: "Leave empty for AWS"},
		},
	},
	{
		ID: "sftp", Name: "SFTP", Backend: "sftp",
		Fields: []Field{
			{Key: "host", Label: "Host", Type: "text", Required: true},
			{Key: "port", Label: "Port", Type: "number", Default: "22"},
			{Key: "user", Label: "Username", Type: "text", Required: true},
			{Key: "pass", Label: "Password", Type: "password", Secret: true},
			{Key: "key_pem", Label: "Private key (PEM)", Type: "textarea", Secret: true},
		},
	},
	{
		ID: "local", Name: "Folder on the server", Backend: "local",
		Fields: []Field{},
	},
}

// Providers lists supported providers.
func Providers() []*Provider { return providers }

// FindProvider returns the provider with id, or nil.
func FindProvider(id string) *Provider {
	for _, p := range providers {
		if p.ID == id {
			return p
		}
	}
	return nil
}

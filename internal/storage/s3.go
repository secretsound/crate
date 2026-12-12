package storage

import (
	"context"
	"io"
)

// S3Config configures an S3-compatible backend (AWS, MinIO, B2, R2).
type S3Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	Prefix    string
	AccessKey string
	SecretKey string
	PathStyle bool
}

// S3 is a placeholder for the S3-compatible backend.
//
// TODO: implement with minio-go or aws-sdk-go-v2. Open must return a
// seekable reader (ranged GETs) so previews keep supporting HTTP Range, and
// the pipeline should download to a temp file since S3 has no LocalPath.
type S3 struct {
	cfg S3Config
}

func NewS3(cfg S3Config) *S3 { return &S3{cfg: cfg} }

func (s *S3) Put(context.Context, string, io.Reader) error  { return ErrNotImplemented }
func (s *S3) PutFile(context.Context, string, string) error { return ErrNotImplemented }
func (s *S3) Stat(context.Context, string) (Info, error)    { return Info{}, ErrNotImplemented }
func (s *S3) Delete(context.Context, string) error          { return ErrNotImplemented }
func (s *S3) Open(context.Context, string) (io.ReadSeekCloser, Info, error) {
	return nil, Info{}, ErrNotImplemented
}

var _ Storage = (*S3)(nil)
var _ Storage = (*Local)(nil)

// Package storage keeps copies of Cachearr's own data in a folder or in S3.
package storage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// Register adds both kinds. Data is Cachearr's own data folder, which is a poor place for its backups.
func Register(reg *adapter.Registry, data string) {
	reg.Register(adapter.Definition{Kind: adapter.Storage, Type: "backup_folder", Name: "Folder", Description: "A folder on another disk, a network share or any other mount.",
		Fields: []adapter.Field{{Key: "folder", Label: "Folder", Type: adapter.Folder, Required: true, Default: "/backup", Help: "It has to exist, and Cachearr's container must be able to write to it. Best on another disk or computer."}},
		New: func(v adapter.Values) (adapter.Service, error) {
			f := v["folder"]
			if !filepath.IsAbs(f) {
				return nil, errors.New("Start the folder with /.")
			}
			return &folder{filepath.Clean(f), filepath.Clean(data)}, nil
		}})
	reg.Register(adapter.Definition{Kind: adapter.Storage, Type: "s3", Name: "S3", Description: "Amazon S3, or anything that works like it, such as Backblaze B2, Cloudflare R2, Wasabi or MinIO.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Help: "Your provider calls it the endpoint. Leave it empty for Amazon S3."},
			{Key: "region", Label: "Region", Type: adapter.Text, Required: true, Default: "us-east-1", Help: "As your provider shows it. Use auto for Cloudflare R2.", Address: true},
			{Key: "bucket", Label: "Bucket", Type: adapter.Text, Required: true, Help: "It has to exist already."},
			{Key: "folder", Label: "Folder in the bucket", Type: adapter.Text, Help: "Leave it empty to use the top of the bucket."},
			{Key: "access_key", Label: "Access key ID", Type: adapter.Text, Required: true},
			{Key: "secret_key", Label: "Secret access key", Type: adapter.Secret, Required: true, Help: "It needs permission to list, read, write and delete in this bucket. A key for only this bucket is safest."},
		}, New: newS3})
}

type folder struct{ path, data string }

func inside(path, parent string) bool {
	r, err := filepath.Rel(parent, path)
	return err == nil && r != ".." && !strings.HasPrefix(r, "../")
}

func (f *folder) Check(context.Context) adapter.Health {
	if st, err := os.Stat(f.path); err != nil || !st.IsDir() {
		return remote.Failed("Cachearr can't find this folder.", "Create the folder, and add it to Cachearr's container if it isn't there yet.")
	}
	x, err := os.CreateTemp(f.path, ".cachearr-check-*")
	if err != nil {
		return remote.Failed("Cachearr can't write to this folder.", "Let the user that Cachearr runs as write to it, and check that the container doesn't have it as read-only.")
	}
	x.Close()
	if err := os.Remove(x.Name()); err != nil {
		return remote.Failed("Cachearr can't delete files in this folder.", "Let the user that Cachearr runs as delete files there. Old backups are removed that way.")
	}
	if inside(f.path, f.data) {
		return adapter.Health{State: adapter.Warning, Message: "This folder is inside Cachearr's own data folder.", Fix: "Losing that disk would lose the backups as well. Choose a folder on another disk."}
	}
	return adapter.Health{State: adapter.OK, Message: "Ready for backups"}
}

func plain(name string) error {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return errors.New("not a file name")
	}
	return nil
}

func (f *folder) Put(ctx context.Context, name, path string) (err error) {
	if err := plain(name); err != nil {
		return err
	}
	if st, err := os.Stat(f.path); err != nil || !st.IsDir() {
		return &remote.Outage{Message: "Cachearr can't find the folder " + f.path + "."}
	}
	defer func() {
		if err != nil && ctx.Err() == nil {
			err = &remote.Outage{Message: "Couldn't write to " + f.path + ": " + reason(err) + "."}
		}
	}()
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	part := filepath.Join(f.path, "."+name+".part")
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	if _, err = io.Copy(out, reader{ctx, in}); err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(part, filepath.Join(f.path, name))
}

// reason leaves out the path, which the message already has.
func reason(err error) string {
	var p *fs.PathError
	if errors.As(err, &p) {
		err = p.Err
	}
	return err.Error()
}

type reader struct {
	ctx context.Context
	r   io.Reader
}

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (f *folder) Files(context.Context) ([]adapter.Stored, error) {
	list, err := os.ReadDir(f.path)
	if err != nil {
		return nil, &remote.Outage{Message: "Cachearr can't read the folder " + f.path + "."}
	}
	out := []adapter.Stored{}
	for _, e := range list {
		if st, err := e.Info(); err == nil && st.Mode().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, adapter.Stored{Name: e.Name(), Size: st.Size(), At: st.ModTime().Unix()})
		}
	}
	return out, nil
}

func (f *folder) Get(_ context.Context, name string) (io.ReadCloser, error) {
	if err := plain(name); err != nil {
		return nil, err
	}
	x, err := os.Open(filepath.Join(f.path, name))
	if err != nil {
		return nil, &remote.Outage{Message: "Couldn't read that backup from " + f.path + "."}
	}
	return x, nil
}

func (f *folder) Delete(_ context.Context, name string) error {
	if err := plain(name); err != nil {
		return err
	}
	return os.Remove(filepath.Join(f.path, name))
}

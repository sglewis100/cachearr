package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

type s3 struct {
	base                   *url.URL
	region, bucket, folder string
	key, secret            string
	client                 *http.Client
	now                    func() time.Time
}

var (
	regions = regexp.MustCompile(`^[a-zA-Z0-9-]{1,64}$`)
	buckets = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,254}$`)
)

func newS3(v adapter.Values) (adapter.Service, error) {
	if !regions.MatchString(v["region"]) {
		return nil, errors.New("The region can only have letters, numbers and dashes.")
	}
	if !buckets.MatchString(v["bucket"]) {
		return nil, errors.New("Enter only the bucket's name, without an address.")
	}
	at := v["url"]
	if at == "" {
		at = "https://s3." + v["region"] + ".amazonaws.com"
	}
	u, err := url.Parse(strings.TrimRight(at, "/"))
	if err != nil || u.Host == "" || u.RawQuery != "" || u.User != nil {
		return nil, errors.New("The address isn't valid.")
	}
	dir := strings.Trim(v["folder"], "/")
	if dir != "" {
		dir += "/"
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 2 * time.Minute
	return &s3{base: u, region: v["region"], bucket: v["bucket"], folder: dir, key: v["access_key"], secret: v["secret_key"], now: time.Now,
		client: &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// escape encodes the way S3 signs: everything but letters, digits and -._~.
func escape(s string, slash bool) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 || slash && c == '/' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func query(q map[string]string) string {
	var out []string
	for k, v := range q {
		out = append(out, escape(k, false)+"="+escape(v, false))
	}
	slices.Sort(out)
	return strings.Join(out, "&")
}

func mac(key []byte, s string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(s))
	return h.Sum(nil)
}

// sign adds an AWS Signature Version 4. Sum is the SHA-256 of the body.
func (s *s3) sign(r *http.Request, sum string) {
	now := s.now().UTC()
	at, day := now.Format("20060102T150405Z"), now.Format("20060102")
	r.Header.Set("X-Amz-Date", at)
	r.Header.Set("X-Amz-Content-Sha256", sum)
	const signed = "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, "host:" + r.URL.Host, "x-amz-content-sha256:" + sum, "x-amz-date:" + at, "", signed, sum}, "\n")
	scope := day + "/" + s.region + "/s3/aws4_request"
	h := sha256.Sum256([]byte(canonical))
	key := mac(mac(mac(mac([]byte("AWS4"+s.secret), day), s.region), "s3"), "aws4_request")
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.key+"/"+scope+", SignedHeaders="+signed+", Signature="+hex.EncodeToString(mac(key, "AWS4-HMAC-SHA256\n"+at+"\n"+scope+"\n"+hex.EncodeToString(h[:]))))
}

const nothing = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" // the sum of an empty body

// call sends a request. The caller closes the body of a reply without an error.
func (s *s3) call(ctx context.Context, method, name, q string, body io.Reader, size int64, sum string) (*http.Response, error) {
	raw := s.base.Scheme + "://" + s.base.Host + s.base.EscapedPath() + "/" + escape(s.bucket, false)
	if name != "" {
		raw += "/" + escape(s.folder+name, true)
	}
	if q != "" {
		raw += "?" + q
	}
	r, err := http.NewRequestWithContext(ctx, method, raw, body)
	if err != nil {
		return nil, &remote.Outage{Message: "The S3 address isn't valid."}
	}
	r.ContentLength = size
	r.Header.Set("User-Agent", "Cachearr")
	s.sign(r, sum)
	res, err := s.client.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &remote.Outage{Message: "Couldn't reach the S3 storage."}
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var e struct{ Code string }
	xml.Unmarshal(b, &e)
	return nil, &remote.Outage{Message: refusal(e.Code, res.StatusCode)}
}

func refusal(code string, status int) string {
	switch code {
	case "NoSuchBucket":
		return "There's no bucket with that name."
	case "InvalidAccessKeyId":
		return "The S3 storage doesn't know that access key ID."
	case "SignatureDoesNotMatch":
		return "The S3 storage didn't accept the secret access key."
	case "AccessDenied", "AllAccessDisabled":
		return "The key isn't allowed to do that in this bucket."
	case "RequestTimeTooSkewed":
		return "This server's clock is wrong, so the S3 storage refuses its requests."
	case "PermanentRedirect", "AuthorizationHeaderMalformed", "IllegalLocationConstraintException", "TemporaryRedirect":
		return "The bucket is in another region. Check the region."
	case "NoSuchKey":
		return "That backup isn't in the bucket any more."
	}
	if status >= 300 && status < 400 {
		return "The bucket is in another region, or the address is wrong."
	}
	if status == http.StatusForbidden {
		return "The S3 storage refused the key."
	}
	return fmt.Sprintf("The S3 storage refused the request (error %d).", status)
}

func (s *s3) Check(ctx context.Context) adapter.Health {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := s.Files(ctx); err != nil {
		if ctx.Err() != nil {
			return remote.Failed("The S3 storage took too long to answer.", "Check the address and this server's internet connection.")
		}
		return remote.Failed(err.Error(), "Check the settings with your provider, then test again.")
	}
	return adapter.Health{State: adapter.OK, Message: "Ready for backups"}
}

func (s *s3) Files(ctx context.Context) ([]adapter.Stored, error) {
	out, next := []adapter.Stored{}, ""
	for range 100 {
		q := map[string]string{"list-type": "2", "prefix": s.folder, "delimiter": "/"}
		if next != "" {
			q["continuation-token"] = next
		}
		res, err := s.call(ctx, "GET", "", query(q), nil, 0, nothing)
		if err != nil {
			return nil, err
		}
		var x struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []struct {
				Key          string
				Size         int64
				LastModified time.Time
			}
			IsTruncated           bool
			NextContinuationToken string
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		res.Body.Close()
		if err != nil || xml.Unmarshal(b, &x) != nil {
			return nil, &remote.Outage{Message: "That address doesn't answer like S3 storage."}
		}
		for _, c := range x.Contents {
			if name := strings.TrimPrefix(c.Key, s.folder); name != "" {
				out = append(out, adapter.Stored{Name: name, Size: c.Size, At: c.LastModified.Unix()})
			}
		}
		if next = x.NextContinuationToken; !x.IsTruncated || next == "" {
			break
		}
	}
	return out, nil
}

func (s *s3) Put(ctx context.Context, name, path string) error {
	if err := plain(name); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	if size > 5<<30 {
		return &remote.Outage{Message: "The backup is over 5 GB, which is too large for S3 storage."}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	res, err := s.call(ctx, "PUT", name, "", io.NopCloser(f), size, hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func (s *s3) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := plain(name); err != nil {
		return nil, err
	}
	res, err := s.call(ctx, "GET", name, "", nil, 0, nothing)
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

func (s *s3) Delete(ctx context.Context, name string) error {
	if err := plain(name); err != nil {
		return err
	}
	res, err := s.call(ctx, "DELETE", name, "", bytes.NewReader(nil), 0, nothing)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

// Package preview makes short clips that any browser can play, on a graphics card where there is one.
package preview

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	Length = 15 // seconds in a clip
	Long   = 60 // in one for a closer look
	height = 480
	keep   = 6 // clips on disk
	age    = time.Hour
)

var (
	ErrMissing = errors.New("FFmpeg isn't installed")
	ErrSlow    = errors.New("the file took too long to read")
	ErrMemory  = errors.New("there wasn't enough memory")
	ErrGone    = errors.New("no such clip")
)

// formats are the only kinds of file FFmpeg may open. A playlist posing as a video could otherwise make it read other files.
const formats = "matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mpegts,mpeg,asf"

type Track struct {
	Language string `json:"language"` // as written in the file, such as "eng"
	Title    string `json:"title"`
	Codec    string `json:"codec"`
	Channels int    `json:"channels,omitempty"`

	index int
}

// Info is what a file says about itself.
type Info struct {
	Seconds   float64 `json:"seconds"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Codec     string  `json:"codec"`
	Range     string  `json:"range"` // "", HDR10, HLG or Dolby Vision
	Audio     []Track `json:"audio"`
	Subtitles []Track `json:"subtitles"`

	video      int
	interlaced bool
	noFallback bool // Dolby Vision without a normal picture underneath
}

// Hardware says what does the converting.
type Hardware struct {
	Name string `json:"name"` // "" for the processor
	Note string `json:"note"` // why a graphics card that's there isn't used
}

// way is one way of making H.264.
type way struct {
	name, device string // device is only for VAAPI
	kind         string // nvidia, vaapi or cpu
}

type Maker struct {
	dir string
	dri string // where graphics cards show up
	sys string
	run func(ctx context.Context, name string, args ...string) ([]byte, error)
	now func() time.Time

	turn  chan struct{} // one conversion at a time
	found sync.Mutex
	ways  []way
	note  string
}

// New keeps clips in dir, and empties it first.
func New(dir string) *Maker {
	m := &Maker{dir: dir, dri: "/dev/dri", sys: "/sys/class/drm", run: run, now: time.Now, turn: make(chan struct{}, 1)}
	m.tidy(0)
	return m
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=/tmp"}
	for _, k := range []string{"LD_LIBRARY_PATH", "LIBVA_DRIVER_NAME", "NVIDIA_VISIBLE_DEVICES", "NVIDIA_DRIVER_CAPABILITIES"} {
		if v, ok := os.LookupEnv(k); ok {
			c.Env = append(c.Env, k+"="+v)
		}
	}
	c.WaitDelay = 3 * time.Second // a read from a stuck mount can't be interrupted
	var out, bad bytes.Buffer
	c.Stdout, c.Stderr = &out, &bad
	err := c.Start()
	if err == nil {
		// If memory runs out, Linux should stop this program and never Cachearr itself.
		_ = os.WriteFile(fmt.Sprintf("/proc/%d/oom_score_adj", c.Process.Pid), []byte("1000"), 0)
		err = c.Wait()
	}
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return nil, ErrMissing
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case starved(err, bad.String()):
		return nil, ErrMemory
	case err != nil:
		lines := strings.Split(strings.TrimSpace(bad.String()), "\n")
		return nil, fmt.Errorf("%w: %s", err, strings.Join(lines[max(0, len(lines)-3):], "; "))
	}
	return out.Bytes(), nil
}

// starved tells whether a program was stopped for lack of memory, as happens when the container has a limit.
func starved(err error, said string) bool {
	var x *exec.ExitError
	if !errors.As(err, &x) {
		return false
	}
	w, ok := x.Sys().(syscall.WaitStatus)
	return ok && w.Signaled() && w.Signal() == syscall.SIGKILL || strings.Contains(said, "Cannot allocate memory")
}

// limited tells a slow file from a person who left.
func limited(ctx context.Context, d time.Duration, f func(context.Context) error) error {
	c, stop := context.WithTimeout(ctx, d)
	defer stop()
	err := f(c)
	if err != nil && c.Err() != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrSlow
	}
	return err
}

func input(path string) []string {
	return []string{"-protocol_whitelist", "file", "-format_whitelist", formats, "-i", "file:" + path}
}

// Look reads a file's own description.
func (m *Maker) Look(ctx context.Context, path string) (*Info, error) {
	var out []byte
	err := limited(ctx, 45*time.Second, func(ctx context.Context) (err error) {
		out, err = m.run(ctx, "ffprobe", append([]string{"-v", "error", "-of", "json", "-show_format", "-show_streams"}, input(path)...)...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return parse(out)
}

func parse(b []byte) (*Info, error) {
	var p struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			Index       int               `json:"index"`
			Kind        string            `json:"codec_type"`
			Codec       string            `json:"codec_name"`
			Profile     string            `json:"profile"`
			Width       int               `json:"width"`
			Height      int               `json:"height"`
			Transfer    string            `json:"color_transfer"`
			Fields      string            `json:"field_order"`
			Channels    int               `json:"channels"`
			Tags        map[string]string `json:"tags"`
			Disposition map[string]int    `json:"disposition"`
			Side        []struct {
				Profile *int `json:"dv_profile"`
				Compat  int  `json:"dv_bl_signal_compatibility_id"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	x := &Info{video: -1, Audio: []Track{}, Subtitles: []Track{}}
	x.Seconds, _ = strconv.ParseFloat(p.Format.Duration, 64)
	for _, s := range p.Streams {
		t := Track{s.Tags["language"], s.Tags["title"], s.Codec, s.Channels, s.Index}
		if t.Language == "und" {
			t.Language = ""
		}
		switch {
		case s.Kind == "video" && x.video < 0 && s.Disposition["attached_pic"] == 0:
			x.video, x.Codec, x.Width, x.Height = s.Index, s.Codec, s.Width, s.Height
			x.interlaced = slices.Contains([]string{"tt", "bb", "tb", "bt"}, s.Fields)
			switch s.Transfer {
			case "smpte2084":
				x.Range = "HDR10"
			case "arib-std-b67":
				x.Range = "HLG"
			}
			for _, d := range s.Side {
				if d.Profile != nil {
					x.Range, x.noFallback = "Dolby Vision", d.Compat == 0
				}
			}
		case s.Kind == "audio":
			x.Audio = append(x.Audio, t)
		case s.Kind == "subtitle":
			x.Subtitles = append(x.Subtitles, t)
		}
	}
	if x.video < 0 {
		return nil, errors.New("there's no video in it")
	}
	return x, nil
}

// Hardware finds out once which graphics card works. A new one needs a restart anyway.
func (m *Maker) Hardware(ctx context.Context) Hardware {
	w, note := m.find(ctx)
	return Hardware{w[0].name, note}
}

func (m *Maker) find(ctx context.Context) ([]way, string) {
	m.found.Lock()
	defer m.found.Unlock()
	if m.ways != nil {
		return m.ways, m.note
	}
	ctx = context.WithoutCancel(ctx)
	try := func(args ...string) error {
		return limited(ctx, 15*time.Second, func(ctx context.Context) error {
			_, err := m.run(ctx, "ffmpeg", args...)
			return err
		})
	}
	picture := []string{"-f", "lavfi", "-i", "testsrc2=s=640x360:d=0.2"}
	var ways []way
	if err := try(slices.Concat([]string{"-nostdin", "-v", "error"}, picture, []string{"-c:v", "h264_nvenc", "-f", "null", "-"})...); err == nil {
		ways = append(ways, way{"NVIDIA graphics card", "", "nvidia"})
	} else if errors.Is(err, ErrMissing) {
		return []way{{kind: "cpu"}}, "" // don't remember it
	}
	note := ""
	devices, _ := filepath.Glob(filepath.Join(m.dri, "renderD*"))
	for _, d := range devices {
		f, err := os.OpenFile(d, os.O_RDWR, 0)
		if errors.Is(err, fs.ErrPermission) {
			group := ""
			if i, err := os.Stat(d); err == nil {
				if s, ok := i.Sys().(*syscall.Stat_t); ok {
					group = fmt.Sprintf(" Add group %d under group_add in compose.yaml.", s.Gid)
				}
			}
			note = "There's a graphics card, but Cachearr isn't allowed to use it." + group
			continue
		}
		if err != nil {
			continue
		}
		f.Close()
		name := "Graphics card"
		b, _ := os.ReadFile(filepath.Join(m.sys, filepath.Base(d), "device/vendor"))
		switch strings.TrimSpace(string(b)) {
		case "0x8086":
			name = "Intel graphics"
		case "0x1002":
			name = "AMD graphics"
		}
		if err := try(slices.Concat([]string{"-nostdin", "-v", "error"}, vaapi(d), picture, []string{"-vf", "format=nv12,hwupload", "-c:v", "h264_vaapi", "-f", "null", "-"})...); err != nil {
			note = name + " was found, but it can't convert video: " + err.Error()
			continue
		}
		ways = append(ways, way{name, d, "vaapi"})
	}
	// A separate card before the one built into the processor.
	slices.SortStableFunc(ways, func(a, b way) int { return cmp.Compare(rank(a), rank(b)) })
	if len(ways) > 0 {
		note = ""
	}
	m.ways, m.note = append(ways, way{kind: "cpu"}), note
	return m.ways, m.note
}

func rank(w way) int {
	return slices.Index([]string{"NVIDIA graphics card", "AMD graphics", "Graphics card", "Intel graphics"}, w.name)
}

func vaapi(device string) []string {
	return []string{"-init_hw_device", "vaapi=g:" + device, "-filter_hw_device", "g"}
}

// attempt is one FFmpeg command: everything on the card, or only the last step.
type attempt struct {
	way  way
	full bool
	lean bool // slower, with less memory: every thread keeps whole pictures
}

func (a attempt) args(x *Info, path string, at float64, audio, length int, out string) []string {
	h := min(height, x.Height)
	h -= h % 2
	hdr := x.Range != ""
	args := []string{"-nostdin", "-v", "error"}
	if a.way.kind == "vaapi" {
		args = append(args, vaapi(a.way.device)...)
	}
	var f []string
	if a.full {
		if a.way.kind == "vaapi" {
			args = append(args, "-hwaccel", "vaapi", "-hwaccel_device", "g", "-hwaccel_output_format", "vaapi")
			if x.interlaced {
				f = append(f, "deinterlace_vaapi")
			}
			if hdr {
				f = append(f, "tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709")
			}
			f = append(f, fmt.Sprintf("scale_vaapi=w=-2:h=%d:format=nv12", h))
		} else {
			args = append(args, "-hwaccel", "cuda", "-hwaccel_output_format", "cuda")
			if x.interlaced {
				f = append(f, "yadif_cuda")
			}
			if hdr {
				f = append(f, "tonemap_cuda=format=yuv420p:p=bt709:t=bt709:m=bt709:tonemap=bt2390")
			}
			f = append(f, fmt.Sprintf("scale_cuda=w=-2:h=%d:format=yuv420p", h))
		}
	} else {
		if x.interlaced {
			f = append(f, "bwdif")
		}
		if x.noFallback {
			f = append(f, "setparams=color_primaries=bt2020:color_trc=smpte2084:colorspace=bt2020nc")
		}
		f = append(f, fmt.Sprintf("scale=-2:%d", h))
		if hdr {
			f = append(f, "tonemapx=tonemap=bt2390:p=bt709:t=bt709:m=bt709:format=yuv420p")
		}
		if a.way.kind == "vaapi" {
			f = append(f, "format=nv12", "hwupload")
		} else {
			f = append(f, "format=yuv420p")
		}
	}
	if a.lean {
		args = append(args, "-threads", "2", "-filter_threads", "1")
	}
	args = append(args, "-ss", strconv.FormatFloat(at, 'f', 1, 64))
	args = append(args, input(path)...)
	args = append(args, "-t", strconv.Itoa(length), "-map", fmt.Sprintf("0:%d", x.video), "-vf", strings.Join(f, ","))
	if audio >= 0 && audio < len(x.Audio) {
		args = append(args, "-map", fmt.Sprintf("0:%d", x.Audio[audio].index), "-c:a", "aac", "-ac", "2", "-b:a", "128k")
	}
	switch a.way.kind {
	case "vaapi":
		args = append(args, "-c:v", "h264_vaapi")
	case "nvidia":
		args = append(args, "-c:v", "h264_nvenc")
	default:
		args = append(args, "-c:v", "libx264", "-preset", "veryfast")
		if a.lean {
			args = append(args, "-threads", "2")
		}
	}
	return append(args, "-b:v", "2M", "-maxrate", "3M", "-bufsize", "6M", "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1", "-movflags", "+faststart", "-f", "mp4", "-y", out)
}

// attempts lists every way that could work, best first.
func attempts(ways []way, x *Info) []attempt {
	var out []attempt
	for _, w := range ways {
		// Cards convert HDR10 themselves. The other kinds need the processor's help for the right colors.
		if w.kind != "cpu" && x.Range != "HLG" && !x.noFallback {
			out = append(out, attempt{way: w, full: true})
		}
		out = append(out, attempt{way: w})
	}
	return out
}

type Clip struct {
	ID   string  `json:"id"`
	At   float64 `json:"at"`
	With string  `json:"with"` // the graphics card's name, or "" for the processor
}

// Make converts so many seconds of a file, starting at at.
func (m *Maker) Make(ctx context.Context, path string, x *Info, at float64, audio, length int) (*Clip, error) {
	select {
	case m.turn <- struct{}{}:
		defer func() { <-m.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return nil, err
	}
	m.tidy(keep - 1)
	at = max(0, min(at, x.Seconds-float64(length)))
	id := rand.Text()
	out := filepath.Join(m.dir, id+".mp4")
	part := out + ".part"
	defer os.Remove(part)
	ways, _ := m.find(ctx)
	var last error
	try := attempts(ways, x)
	for n := 0; n < len(try); n++ {
		a := try[n]
		last = limited(ctx, time.Duration(75+length)*time.Second, func(ctx context.Context) error {
			_, err := m.run(ctx, "ffmpeg", a.args(x, path, at, audio, length, part)...)
			return err
		})
		if last == nil {
			if i, err := os.Stat(part); err != nil || i.Size() < 2000 {
				last = errors.New("no picture came out")
				continue
			}
			return &Clip{id, at, a.way.name}, os.Rename(part, out)
		}
		if errors.Is(last, ErrMemory) && !a.lean {
			try = append(try[:n+1], attempt{way: way{kind: "cpu"}, lean: true})
			continue
		}
		if ctx.Err() != nil || errors.Is(last, ErrSlow) || errors.Is(last, ErrMissing) {
			return nil, last
		}
	}
	return nil, last
}

// Open returns a finished clip.
func (m *Maker) Open(id string) (*os.File, error) {
	if strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" || id == "" {
		return nil, ErrGone
	}
	f, err := os.Open(filepath.Join(m.dir, id+".mp4"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrGone
	}
	return f, err
}

// Tidy removes old clips.
func (m *Maker) Tidy() { m.tidy(keep) }

func (m *Maker) tidy(most int) {
	names, _ := filepath.Glob(filepath.Join(m.dir, "*.mp4*"))
	type old struct {
		path string
		at   time.Time
	}
	var list []old
	for _, n := range names {
		if i, err := os.Stat(n); err == nil {
			list = append(list, old{n, i.ModTime()})
		}
	}
	slices.SortFunc(list, func(a, b old) int { return b.at.Compare(a.at) })
	for i, x := range list {
		if i >= most || m.now().Sub(x.at) > age {
			os.Remove(x.path)
		}
	}
}

// texts are the kinds of subtitles that can be read as words. Others are pictures.
var texts = []string{"subrip", "ass", "ssa", "mov_text", "webvtt", "text"}

const (
	wordsSpots  = 5
	wordsBudget = 200e6 // bytes to read at most
)

// Words reads what's said at a few points of a file from its own subtitles, or "" if it has none.
func (m *Maker) Words(ctx context.Context, path string, x *Info) (string, error) {
	n := slices.IndexFunc(x.Subtitles, func(t Track) bool {
		return slices.Contains(texts, t.Codec) && (t.Language == "eng" || t.Language == "en") && !strings.Contains(strings.ToLower(t.Title), "forced")
	})
	if n < 0 || x.Seconds < 300 {
		return "", nil
	}
	file, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	// Reading a minute of subtitles means reading that minute of the whole file, from a debrid service. So
	// the bigger a file, the less of it, and nothing of those where it would be too little to tell.
	long := min(60, wordsBudget/wordsSpots/(float64(file.Size())/x.Seconds))
	if long < 20 {
		return "", nil
	}
	var all strings.Builder
	err = limited(ctx, time.Minute, func(ctx context.Context) error {
		for k := range wordsSpots {
			at := x.Seconds * float64(2*k+1) / (2 * wordsSpots)
			args := slices.Concat([]string{"-nostdin", "-v", "error", "-ss", strconv.FormatFloat(at, 'f', 0, 64), "-t", strconv.FormatFloat(long, 'f', 0, 64)}, input(path), []string{"-map", fmt.Sprintf("0:%d", x.Subtitles[n].index), "-f", "srt", "pipe:1"})
			out, err := m.run(ctx, "ffmpeg", args...)
			if err != nil {
				return err
			}
			all.Write(out)
			all.WriteByte('\n')
		}
		return nil
	})
	return all.String(), err
}

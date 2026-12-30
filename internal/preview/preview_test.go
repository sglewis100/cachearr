package preview

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const probe = `{"format":{"duration":"6600.5"},"streams":[
 {"index":0,"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}},
 {"index":1,"codec_type":"video","codec_name":"hevc","width":3840,"height":1600,"color_transfer":"smpte2084","field_order":"progressive"},
 {"index":2,"codec_type":"audio","codec_name":"truehd","channels":8,"tags":{"language":"eng","title":"Atmos"}},
 {"index":3,"codec_type":"audio","codec_name":"ac3","channels":6,"tags":{"language":"und"}},
 {"index":4,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"fre"}}]}`

func TestReadsDescription(t *testing.T) {
	x, err := parse([]byte(probe))
	if err != nil {
		t.Fatal(err)
	}
	if x.video != 1 || x.Range != "HDR10" || x.Seconds != 6600.5 || len(x.Audio) != 2 || x.Audio[1].Language != "" || x.Subtitles[0].Language != "fre" {
		t.Errorf("%+v", x)
	}
	dv, _ := parse([]byte(`{"streams":[{"codec_type":"video","side_data_list":[{"side_data_type":"x"},{"dv_profile":5,"dv_bl_signal_compatibility_id":0}]}]}`))
	if dv.Range != "Dolby Vision" || !dv.noFallback {
		t.Errorf("%+v", dv)
	}
	if _, err := parse([]byte(`{"streams":[{"codec_type":"audio"}]}`)); err == nil {
		t.Error("a file without video must fail")
	}
}

// bench is a Maker with a pretend FFmpeg.
func bench(t *testing.T, works func(args string) bool) (*Maker, *[]string) {
	d := t.TempDir()
	m := New(filepath.Join(d, "clips"))
	m.dri, m.sys = filepath.Join(d, "dri"), filepath.Join(d, "sys")
	calls := &[]string{}
	m.run = func(_ context.Context, name string, args ...string) ([]byte, error) {
		all := strings.Join(args, " ")
		if !works(all) {
			return nil, errors.New("unsupported")
		}
		if out := args[len(args)-1]; out != "-" {
			*calls = append(*calls, all)
			return nil, os.WriteFile(out, make([]byte, 5000), 0o600)
		}
		return nil, nil
	}
	return m, calls
}

func card(t *testing.T, m *Maker, vendor string) {
	os.MkdirAll(m.dri, 0o755)
	os.MkdirAll(filepath.Join(m.sys, "renderD128/device"), 0o755)
	if err := errors.Join(os.WriteFile(filepath.Join(m.dri, "renderD128"), nil, 0o600), os.WriteFile(filepath.Join(m.sys, "renderD128/device/vendor"), []byte(vendor+"\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func TestPicksTheCardAndFallsBack(t *testing.T) {
	x, _ := parse([]byte(probe))
	for _, c := range []struct {
		name, vendor, fails, with, want string
	}{
		{"intel", "0x8086", "nvenc", "Intel graphics", "tonemap_vaapi"},
		{"amd can't tone map", "0x1002", "nvenc|tonemap_vaapi", "AMD graphics", "tonemapx=tonemap=bt2390:p=bt709:t=bt709:m=bt709:format=yuv420p,format=nv12,hwupload"},
		{"nvidia first", "0x8086", "", "NVIDIA graphics card", "tonemap_cuda"},
		{"nvidia encodes only", "0x8086", "-hwaccel cuda", "NVIDIA graphics card", "h264_nvenc"},
		{"no card works", "0x8086", "nvenc|vaapi", "", "libx264"},
	} {
		m, calls := bench(t, func(a string) bool {
			return c.fails == "" || !slices.ContainsFunc(strings.Split(c.fails, "|"), func(f string) bool { return strings.Contains(a, f) })
		})
		card(t, m, c.vendor)
		got, err := m.Make(t.Context(), "/m/a.mkv", x, 60, 1, Length)
		if err != nil || got.With != c.with || !strings.Contains((*calls)[0], c.want) || !strings.Contains((*calls)[0], "-map 0:3 ") || !strings.Contains((*calls)[0], "-map 0:1 ") {
			t.Errorf("%s: %+v %v %v", c.name, got, err, *calls)
		}
	}
}

func TestExplainsACardItMayNotUse(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may use anything")
	}
	m, _ := bench(t, func(a string) bool { return !strings.Contains(a, "nvenc") })
	card(t, m, "0x8086")
	os.Chmod(filepath.Join(m.dri, "renderD128"), 0)
	if h := m.Hardware(t.Context()); h.Name != "" || !strings.Contains(h.Note, "group_add") {
		t.Errorf("%+v", h)
	}
}

func TestClips(t *testing.T) {
	m, calls := bench(t, func(a string) bool { return !strings.Contains(a, "nvenc") })
	x, _ := parse([]byte(probe))
	var ids []string
	for range keep + 3 {
		c, err := m.Make(t.Context(), "/m/a.mkv", x, 99999, 0, Length)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	if !strings.Contains((*calls)[0], "-ss 6585.5 ") {
		t.Error("a start past the end must give the last seconds:", (*calls)[0])
	}
	if n, _ := filepath.Glob(filepath.Join(m.dir, "*")); len(n) != keep {
		t.Error("clips on disk:", len(n))
	}
	f, err := m.Open(ids[len(ids)-1])
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(f); len(b) != 5000 {
		t.Error("wrong clip")
	}
	f.Close()
	for _, bad := range []string{"", "../secret", "NOPE", ids[0]} {
		if _, err := m.Open(bad); !errors.Is(err, ErrGone) {
			t.Error(bad, err)
		}
	}
	if New(m.dir); true {
		if n, _ := filepath.Glob(filepath.Join(m.dir, "*")); len(n) != 0 {
			t.Error("old clips stayed after a restart")
		}
	}
}

func TestWithoutFFmpeg(t *testing.T) {
	m := New(t.TempDir())
	m.run = func(context.Context, string, ...string) ([]byte, error) { return nil, ErrMissing }
	if _, err := m.Look(t.Context(), "/m/a.mkv"); !errors.Is(err, ErrMissing) {
		t.Error(err)
	}
	if _, err := m.Make(t.Context(), "/m/a.mkv", &Info{Height: 480}, 0, 0, Long); !errors.Is(err, ErrMissing) {
		t.Error(err)
	}
}

func TestTriesAgainWithLessMemory(t *testing.T) {
	x, _ := parse([]byte(probe))
	for _, c := range []struct {
		enough string // what must be in the command for it to fit
		tries  int
		err    error
	}{{"libx264", 1, nil}, {"-threads 2", 2, nil}, {"never", 2, ErrMemory}} {
		m, _ := bench(t, func(a string) bool { return !strings.Contains(a, "nvenc") })
		inner, tries := m.run, 0
		m.run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if args[len(args)-1] != "-" {
				if tries++; !strings.Contains(strings.Join(args, " "), c.enough) {
					return nil, ErrMemory
				}
			}
			return inner(ctx, name, args...)
		}
		if _, err := m.Make(t.Context(), "/m/a.mkv", x, 60, 0, Length); !errors.Is(err, c.err) || tries != c.tries {
			t.Errorf("%s: %v after %d", c.enough, err, tries)
		}
	}
	if _, err := run(t.Context(), "sh", "-c", "kill -9 $$"); !errors.Is(err, ErrMemory) {
		t.Error("a program the system stopped:", err)
	}
	if out, err := run(t.Context(), "sh", "-c", "sleep 0.3; cat /proc/$$/oom_score_adj"); runtime.GOOS == "linux" && (err != nil || strings.TrimSpace(string(out)) != "1000") {
		t.Errorf("it should be the first to go: %s %v", out, err)
	}
	if _, err := run(t.Context(), "sh", "-c", "exit 1"); err == nil || errors.Is(err, ErrMemory) {
		t.Error("one that failed by itself:", err)
	}
}

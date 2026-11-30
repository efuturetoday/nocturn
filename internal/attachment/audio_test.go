package attachment_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/efuturetoday/nocturn/internal/attachment"
)

// box is an ISO media box: its size, its type, its body.
func box(kind string, body ...[]byte) []byte {
	inner := bytes.Join(body, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(inner)))
	return append(append(out, kind...), inner...)
}

// mp4 is an MP4 file with one track per handler type ("soun", "vide"), as a recorder writes it.
func mp4(handlers ...string) []byte {
	var traks [][]byte
	for _, h := range handlers {
		hdlr := box("hdlr", make([]byte, 8), []byte(h), make([]byte, 12))
		traks = append(traks, box("trak", box("mdia", hdlr)))
	}
	return append(box("ftyp", []byte("M4A \x00\x00\x00\x00M4A ")), append(box("moov", traks...), box("mdat", make([]byte, 64))...)...)
}

// el is an EBML element with a one-byte size; unknown writes the size every streaming recorder
// writes for its Segment and Clusters.
func el(id []byte, body ...[]byte) []byte {
	inner := bytes.Join(body, nil)
	return append(append(append([]byte{}, id...), 0x80|byte(len(inner))), inner...)
}

func unknownSized(id []byte, body ...[]byte) []byte {
	return append(append(append([]byte{}, id...), 0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF), bytes.Join(body, nil)...)
}

// webm is a WebM file with one track per type (2 sound, 1 video), then a cluster of unknown size.
func webm(types ...byte) []byte {
	header := el([]byte{0x1A, 0x45, 0xDF, 0xA3}, el([]byte{0x42, 0x82}, []byte("webm")))
	var entries [][]byte
	for i, t := range types {
		codec := "A_OPUS"
		if t == 1 {
			codec = "V_VP8"
		}
		entries = append(entries, el([]byte{0xAE}, el([]byte{0xD7}, []byte{byte(i + 1)}), el([]byte{0x83}, []byte{t}), el([]byte{0x86}, []byte(codec))))
	}
	tracks := el([]byte{0x16, 0x54, 0xAE, 0x6B}, entries...)
	cluster := unknownSized([]byte{0x1F, 0x43, 0xB6, 0x75}, make([]byte, 64))
	return append(header, unknownSized([]byte{0x18, 0x53, 0x80, 0x67}, el([]byte{0x15, 0x49, 0xA9, 0x66}, []byte{0x2A, 0xD7, 0xB1, 0x83, 0x0F, 0x42, 0x40}), tracks, cluster)...)
}

var (
	ogg = append(append([]byte("OggS"), make([]byte, 24)...), append([]byte("OpusHead"), make([]byte, 64)...)...)
	wav = append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 64)...)
	aac = append([]byte{0xFF, 0xF1, 0x50, 0x80}, make([]byte, 64)...)
)

func TestPut_SniffsRecordings(t *testing.T) {
	s := open(t, t.TempDir(), 1<<10)
	for _, tt := range []struct {
		name string
		data []byte
		mime string
		err  error
	}{
		{"webm with opus", webm(2), attachment.MIMEWebM, nil},
		{"ogg with opus", ogg, attachment.MIMEOgg, nil},
		{"mp4 with aac", mp4("soun"), attachment.MIMEMP4, nil},
		{"adts aac", aac, attachment.MIMEAAC, nil},
		{"wav", wav, attachment.MIMEWAV, nil},
		{"a webm film", webm(1, 2), "", attachment.ErrUnsupported},
		{"a webm without tracks", webm(), "", attachment.ErrUnsupported},
		{"an mp4 film", mp4("vide", "soun"), "", attachment.ErrUnsupported},
		{"an mp4 of nothing", mp4(), "", attachment.ErrUnsupported},
		{"a truncated mp4", mp4("soun")[:40], "", attachment.ErrUnsupported},
		{"ogg with vorbis", append(append([]byte("OggS"), make([]byte, 24)...), append([]byte("\x01vorbis"), make([]byte, 64)...)...), "", attachment.ErrUnsupported},
		{"matroska", append(el([]byte{0x1A, 0x45, 0xDF, 0xA3}, el([]byte{0x42, 0x82}, []byte("matroska"))), make([]byte, 32)...), "", attachment.ErrUnsupported},
		{"mp3", append([]byte("ID3\x04"), make([]byte, 64)...), "", attachment.ErrUnsupported},
	} {
		t.Run(tt.name, func(t *testing.T) {
			info, err := s.Put(bytes.NewReader(tt.data))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if err == nil && (info.MIME != tt.mime || !attachment.IsAudio(info.MIME)) {
				t.Fatalf("info = %+v, want %s", info, tt.mime)
			}
		})
	}
}

func TestPut_ARecordingHasALimitOfItsOwn(t *testing.T) {
	rec := webm(2)
	s, err := attachment.Open(t.TempDir(), attachment.Limits{MaxBytes: int64(len(jpeg)), MaxAudioBytes: int64(len(rec)), PerMessage: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Put(bytes.NewReader(rec)); err != nil {
		t.Fatalf("a recording of exactly its limit: %v", err)
	}
	if _, err := s.Put(bytes.NewReader(append(jpeg, make([]byte, len(rec))...))); !errors.Is(err, attachment.ErrTooLarge) {
		t.Fatalf("an image within the recording's limit and over its own: err = %v, want ErrTooLarge", err)
	}
	if _, err := s.Put(bytes.NewReader(append(rec, 0))); !errors.Is(err, attachment.ErrTooLarge) {
		t.Fatalf("one byte over: err = %v, want ErrTooLarge", err)
	}
}

func TestUse_ARefIsUsedAsWhatItIs(t *testing.T) {
	s := open(t, t.TempDir(), 1<<10)
	rec, err := s.Put(bytes.NewReader(ogg))
	if err != nil {
		t.Fatal(err)
	}
	pic, err := s.Put(bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Use(rec.Ref); !errors.Is(err, attachment.ErrNotImage) {
		t.Fatalf("Use(recording) = %v, want ErrNotImage: a model is never shown a recording as a picture", err)
	}
	if _, err := s.UseAudio(pic.Ref, 1000); !errors.Is(err, attachment.ErrNotAudio) {
		t.Fatalf("UseAudio(image) = %v, want ErrNotAudio", err)
	}
	a, err := s.UseAudio(rec.Ref, -5)
	if err != nil || a.MIME != attachment.MIMEOgg || a.Ref != rec.Ref || a.DurationMs != 0 {
		t.Fatalf("UseAudio = %+v, %v", a, err)
	}
}

// What a recorder really writes: Chrome's MediaRecorder (fake microphone) in WebM with Opus, a Segment
// and Clusters of unknown size, and in fragmented MP4 (moov before moof/mdat). The fixtures are
// testdata/chrome-*; they pin the track walks against bytes no hand-built fixture imitates.
func TestPut_TakesWhatARecorderWrites(t *testing.T) {
	s := open(t, t.TempDir(), 1<<20)
	for name, want := range map[string]string{"chrome-opus.webm": attachment.MIMEWebM, "chrome-aac.mp4": attachment.MIMEMP4} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		info, err := s.Put(bytes.NewReader(data))
		if err != nil || info.MIME != want {
			t.Errorf("%s: %+v, %v; want %s", name, info, err, want)
		}
	}
}

package attachment

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// The audio a voice note is recorded as, by what a phone's recorder writes: WebM or Ogg with Opus
// (Chrome, Android, Firefox), MP4 with AAC (Safari, iOS), bare AAC in ADTS frames, and WAV.
const (
	MIMEWebM = "audio/webm"
	MIMEOgg  = "audio/ogg"
	MIMEMP4  = "audio/mp4"
	MIMEAAC  = "audio/aac"
	MIMEWAV  = "audio/wav"
)

// ErrNotAudio is a ref that names an image where a recording was expected.
var ErrNotAudio = errors.New("attachment: not a recording")

// ErrNotImage is a ref that names a recording where an image was expected: a recording is never shown
// to a model as a picture.
var ErrNotImage = errors.New("attachment: not an image")

// IsAudio reports whether mime, as Sniff names it, is a recording.
func IsAudio(mime string) bool {
	switch mime {
	case MIMEWebM, MIMEOgg, MIMEMP4, MIMEAAC, MIMEWAV:
		return true
	}
	return false
}

// sniffAudio names a recording's container from its first bytes, "" for none of them. The containers
// that also carry video (WebM, MP4) are only named here; soundOnly reads the whole file before it is
// kept.
func sniffAudio(data []byte) string {
	head := data[:min(len(data), sniffLen)]
	switch {
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}) && bytes.Contains(head, []byte("webm")):
		return MIMEWebM
	case len(data) >= 36 && string(data[:4]) == "OggS" && string(data[28:36]) == "OpusHead":
		return MIMEOgg
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE":
		return MIMEWAV
	case len(data) >= 12 && string(data[4:8]) == "ftyp" && mp4AudioBrand(string(data[8:12])):
		return MIMEMP4
	case len(data) >= 2 && data[0] == 0xFF && data[1]&0xF6 == 0xF0:
		// The ADTS sync word: twelve set bits, then the layer, which is always 0.
		return MIMEAAC
	}
	return ""
}

// mp4AudioBrand reports whether an ISO media file's major brand is one an audio recorder writes. The
// brand says nothing about the tracks; soundOnly does.
func mp4AudioBrand(brand string) bool {
	switch brand {
	case "M4A ", "M4B ", "mp41", "mp42", "isom", "iso2", "iso4", "iso5", "iso6", "dash":
		return true
	}
	return false
}

// soundOnly checks that the whole of a recording holds sound and nothing else: an MP4 or a WebM file
// with a video track is a film, which the sniff of its first bytes cannot tell apart.
func soundOnly(mime string, data []byte) error {
	var kinds []string
	var err error
	switch mime {
	case MIMEMP4:
		kinds, err = mp4Handlers(data)
	case MIMEWebM:
		kinds, err = webmTrackTypes(data)
	default:
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	sound := false
	for _, k := range kinds {
		if k != "soun" {
			return fmt.Errorf("%w: a %q track", ErrUnsupported, k)
		}
		sound = true
	}
	if !sound {
		return fmt.Errorf("%w: no sound track", ErrUnsupported)
	}
	return nil
}

// mp4Handlers lists the handler type of every track of an ISO media file (moov/trak/mdia/hdlr):
// "soun" for sound, "vide" for video.
func mp4Handlers(data []byte) ([]string, error) {
	var out []string
	err := mp4Walk(data, func(path, box string, body []byte) error {
		if path == "moov/trak/mdia" && box == "hdlr" {
			// A full box: version and flags (4), pre_defined (4), then the handler type.
			if len(body) < 12 {
				return errors.New("a short hdlr box")
			}
			out = append(out, string(body[8:12]))
		}
		return nil
	}, "")
	return out, err
}

// mp4Walk calls visit for every box in data, descending into the boxes that hold tracks.
func mp4Walk(data []byte, visit func(path, box string, body []byte) error, path string) error {
	for len(data) > 0 {
		if len(data) < 8 {
			return errors.New("a truncated box")
		}
		size := uint64(binary.BigEndian.Uint32(data))
		box := string(data[4:8])
		head := uint64(8)
		switch size {
		case 0: // to the end of the file
			size = uint64(len(data))
		case 1: // a 64-bit size follows the type
			if len(data) < 16 {
				return errors.New("a truncated box")
			}
			size, head = binary.BigEndian.Uint64(data[8:16]), 16
		}
		if size < head || size > uint64(len(data)) {
			return fmt.Errorf("a %q box of %d bytes", box, size)
		}
		body := data[head:size]
		if err := visit(path, box, body); err != nil {
			return err
		}
		switch box {
		case "moov", "trak", "mdia":
			if err := mp4Walk(body, visit, join(path, box)); err != nil {
				return err
			}
		}
		data = data[size:]
	}
	return nil
}

func join(path, box string) string {
	if path == "" {
		return box
	}
	return path + "/" + box
}

// The Matroska element ids a WebM file's tracks are found by.
const (
	ebmlHeader = 0x1A45DFA3
	segment    = 0x18538067
	tracks     = 0x1654AE6B
	trackEntry = 0xAE
	trackType  = 0x83
	cluster    = 0x1F43B675
)

// webmTrackTypes lists the type of every track of a WebM file, named as mp4Handlers names them
// ("soun", "vide", or the number of another type). A recorder streaming as it records writes its
// Segment and Clusters with an unknown size, so the walk reads up to the first Cluster: the tracks
// come before it.
func webmTrackTypes(data []byte) ([]string, error) {
	id, _, rest, err := ebmlElement(data)
	if err != nil || id != ebmlHeader {
		return nil, errors.New("no EBML header")
	}
	id, body, _, err := ebmlElement(rest)
	if err != nil || id != segment {
		return nil, errors.New("no segment")
	}
	for len(body) > 0 {
		id, el, next, err := ebmlElement(body)
		if err != nil {
			return nil, err
		}
		switch id {
		case cluster:
			return nil, errors.New("no tracks before the first cluster")
		case tracks:
			return trackTypes(el)
		}
		body = next
	}
	return nil, errors.New("no tracks")
}

// trackTypes reads the TrackType of each TrackEntry in a Tracks element.
func trackTypes(data []byte) ([]string, error) {
	var out []string
	for len(data) > 0 {
		id, entry, next, err := ebmlElement(data)
		if err != nil {
			return nil, err
		}
		if id == trackEntry {
			kind := "none"
			for len(entry) > 0 {
				fid, field, rest, err := ebmlElement(entry)
				if err != nil {
					return nil, err
				}
				if fid == trackType && len(field) == 1 {
					switch field[0] {
					case 1:
						kind = "vide"
					case 2:
						kind = "soun"
					default:
						kind = fmt.Sprint(field[0])
					}
				}
				entry = rest
			}
			out = append(out, kind)
		}
		data = next
	}
	return out, nil
}

// ebmlElement splits the element at the start of data into its id (marker bits kept, as the
// specification writes ids), its body and what follows it. An element of unknown size runs to the end
// of data.
func ebmlElement(data []byte) (id uint64, body, rest []byte, err error) {
	id, n, ok := vint(data, false)
	if !ok || n > 4 {
		return 0, nil, nil, errors.New("a bad element id")
	}
	size, m, ok := vint(data[n:], true)
	if !ok {
		return 0, nil, nil, errors.New("a bad element size")
	}
	start := n + m
	if size == unknownSize || size > uint64(len(data)-start) {
		if size != unknownSize {
			return 0, nil, nil, errors.New("an element past the end")
		}
		return id, data[start:], nil, nil
	}
	end := start + int(size)
	return id, data[start:end], data[end:], nil
}

// unknownSize is what vint answers for a size whose value bits are all set.
const unknownSize = ^uint64(0)

// vint reads an EBML variable-length integer: the count of leading zero bits of its first byte is how
// many more bytes follow. strip drops the length marker (a size); an id keeps it.
func vint(data []byte, strip bool) (uint64, int, bool) {
	if len(data) == 0 || data[0] == 0 {
		return 0, 0, false
	}
	n := 1
	for mask := byte(0x80); data[0]&mask == 0; mask >>= 1 {
		n++
	}
	if n > 8 || len(data) < n {
		return 0, 0, false
	}
	v := uint64(data[0])
	if strip {
		v &= uint64(0xFF >> n)
	}
	allOnes := v == uint64(0xFF>>n)
	for _, b := range data[1:n] {
		v = v<<8 | uint64(b)
		allOnes = allOnes && b == 0xFF
	}
	if strip && allOnes {
		return unknownSize, n, true
	}
	return v, n, true
}

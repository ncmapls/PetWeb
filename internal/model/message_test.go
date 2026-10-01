package model

import (
	"strings"
	"testing"
)

// TestClassifyFile проверяет, каким сообщением становится файл.
func TestClassifyFile(t *testing.T) {
	tests := []struct {
		name, requested, detected string
		kind, served              string
		ok                        bool
	}{
		{"картинка", "", "image/png", KindPhoto, "image/png", true},
		{"гифка", "", "image/gif", KindGIF, "image/gif", true},
		{"видео", "", "video/mp4", KindVideo, "video/mp4", true},
		{"документ", "", "application/pdf", KindFile, "application/octet-stream", true},
		{"HTML только скачивается", "", "text/html", KindFile, "application/octet-stream", true},
		{"голосовое из Chrome", KindVoice, "video/webm", KindVoice, "audio/webm", true},
		{"голосовое из Firefox", KindVoice, "application/ogg", KindVoice, "audio/ogg", true},
		{"голосовое из Safari", KindVoice, "video/mp4", KindVoice, "audio/mp4", true},
		{"голосовое — не звук", KindVoice, "image/png", "", "", false},
		{"кружок", KindCircle, "video/webm", KindCircle, "video/webm", true},
		{"кружок — не видео", KindCircle, "application/ogg", "", "", false},
		{"неизвестный вид", "sticker", "image/png", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, served, err := ClassifyFile(tt.requested, tt.detected)
			if (err == nil) != tt.ok || kind != tt.kind || served != tt.served {
				t.Errorf("получили (%q, %q, %v), ожидали (%q, %q, ok=%v)", kind, served, err, tt.kind, tt.served, tt.ok)
			}
		})
	}
}

// TestMessageLabels проверяет подписи для списка чатов.
func TestMessageLabels(t *testing.T) {
	m := &Message{Kind: KindFile, FileName: "отчёт.pdf", Text: "первая строка\nвторая"}
	if got := m.Label(); got != "отчёт.pdf" {
		t.Errorf("Label файла: %q", got)
	}
	if got := m.Snippet(); got != "первая строка" {
		t.Errorf("Snippet: %q", got)
	}
	if got := (&Message{Kind: KindText}).Label(); got != "" {
		t.Errorf("у текста не должно быть подписи вида, получили %q", got)
	}

	d := &Dialog{Peer: &User{ID: 2}, Last: &Message{ID: 10, SenderID: 1}, PeerRead: 9}
	if !d.LastOut() || d.LastRead() {
		t.Errorf("своё непрочитанное сообщение: LastOut=%v LastRead=%v", d.LastOut(), d.LastRead())
	}
	d.PeerRead = 10
	if !d.LastRead() {
		t.Error("собеседник дочитал до последнего сообщения — должно быть прочитано")
	}
}

func TestFirstLine(t *testing.T) {
	cases := map[string]string{
		"короткая":              "короткая",
		"первая\nвторая":        "первая",
		strings.Repeat("я", 12): strings.Repeat("я", 10) + "…",
	}
	for in, want := range cases {
		if got := FirstLine(in, 10); got != want {
			t.Errorf("FirstLine(%q) = %q, ожидали %q", in, got, want)
		}
	}
}

func TestValidateText(t *testing.T) {
	if err := ValidateText(strings.Repeat("я", MaxMessageLen)); err != nil {
		t.Errorf("ровно %d символов должно проходить: %v", MaxMessageLen, err)
	}
	if err := ValidateText(strings.Repeat("я", MaxMessageLen+1)); err == nil {
		t.Error("слишком длинное сообщение должно отклоняться")
	}
}

func TestCleanFileName(t *testing.T) {
	cases := map[string]string{
		"отчёт.pdf":              "отчёт.pdf",
		`C:\Users\me\photo.jpg`:  "photo.jpg",
		"../../etc/passwd":       "passwd",
		"плохое\r\nимя.txt":      "плохоеимя.txt",
		"   ":                    "file",
		"..":                     "file",
		strings.Repeat("a", 300): strings.Repeat("a", MaxFileNameLen),
	}
	for in, want := range cases {
		if got := CleanFileName(in); got != want {
			t.Errorf("CleanFileName(%q) = %q, ожидали %q", in, got, want)
		}
	}
}

func TestParseDurationAndWaveform(t *testing.T) {
	durations := map[string]int{"7": 7, " 12 ": 12, "-1": 0, "abc": 0, "99999": 0}
	for in, want := range durations {
		if got := ParseDuration(in); got != want {
			t.Errorf("ParseDuration(%q) = %d, ожидали %d", in, got, want)
		}
	}
	waves := map[string]string{"0123456789": "0123456789", "12a3": "", strings.Repeat("5", 101): ""}
	for in, want := range waves {
		if got := CleanWaveform(in); got != want {
			t.Errorf("CleanWaveform(%q) = %q, ожидали %q", in, got, want)
		}
	}
}

func TestStickerRefs(t *testing.T) {
	builtin := map[string]bool{
		"cat/hello": true,
		"cat/nope":  false, // такой картинки в наборе нет
		"dog/hello": false, // такого набора нет
		"hello":     false,
		"u/abc.png": false, // это свой стикер, а не встроенный
	}
	for ref, want := range builtin {
		if got := IsBuiltinSticker(ref); got != want {
			t.Errorf("IsBuiltinSticker(%q) = %v, ожидали %v", ref, got, want)
		}
	}

	if file, ok := UserStickerFile("u/abc.png"); !ok || file != "abc.png" {
		t.Errorf("UserStickerFile: %q, %v", file, ok)
	}
	for _, bad := range []string{"cat/hello", "u/", "u/../secret", `u/a\b`} {
		if _, ok := UserStickerFile(bad); ok {
			t.Errorf("UserStickerFile(%q) должен отказать", bad)
		}
	}
	if ref := (Sticker{File: "abc.png"}).Ref(); ref != "u/abc.png" {
		t.Errorf("Ref = %q", ref)
	}
	for _, kind := range []string{KindGIF, KindSticker} {
		if (&Message{Kind: kind}).Label() == "" {
			t.Errorf("у вида %q нет подписи для списка чатов", kind)
		}
	}
}

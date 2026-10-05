package hub

import "testing"

func TestPublishReachesAllTabsOfUser(t *testing.T) {
	h := New()
	tab1, off1 := h.Subscribe(1)
	tab2, off2 := h.Subscribe(1)
	other, offOther := h.Subscribe(2)
	defer off1()
	defer off2()
	defer offOther()

	h.Publish(1, Event{Name: "message", Data: []byte(`{}`)})

	for i, tab := range []<-chan Event{tab1, tab2} {
		select {
		case e := <-tab:
			if e.Name != "message" {
				t.Errorf("вкладка %d: событие %q", i+1, e.Name)
			}
		default:
			t.Errorf("вкладка %d не получила событие", i+1)
		}
	}
	select {
	case e := <-other:
		t.Errorf("чужой пользователь получил событие %q", e.Name)
	default:
	}
}

func TestUnsubscribe(t *testing.T) {
	h := New()
	tab, off := h.Subscribe(1)
	off()
	off() // повторная отписка не должна паниковать

	if _, open := <-tab; open {
		t.Error("после отписки канал должен быть закрыт")
	}
	h.Publish(1, Event{Name: "message"}) // и публикация без подписчиков — тоже
}

func TestSlowTabIsDisconnected(t *testing.T) {
	h := New()
	tab, off := h.Subscribe(1)
	defer off()

	// Никто не читает канал: после bufferSize событий вкладку отключают,
	// а Publish при этом не зависает.
	for range bufferSize + 1 {
		h.Publish(1, Event{Name: "message"})
	}
	n := 0
	for range tab {
		n++
	}
	if n != bufferSize {
		t.Errorf("в очереди было %d событий, ожидали %d", n, bufferSize)
	}
}

func TestClose(t *testing.T) {
	h := New()
	h.Close()
	h.Close() // повторный вызов безопасен
	select {
	case <-h.Done():
	default:
		t.Error("после Close канал Done должен быть закрыт")
	}
}

func TestCount(t *testing.T) {
	h := New()
	_, off1 := h.Subscribe(1)
	_, off2 := h.Subscribe(1)
	_, off3 := h.Subscribe(2)
	defer off3()
	if h.Count(1) != 2 || h.Count(2) != 1 || h.Count(3) != 0 {
		t.Fatalf("вкладок: %d, %d, %d — ожидали 2, 1, 0", h.Count(1), h.Count(2), h.Count(3))
	}
	off1()
	off2()
	if h.Count(1) != 0 {
		t.Errorf("после закрытия вкладок осталось %d", h.Count(1))
	}
}

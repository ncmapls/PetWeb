package view

// chat.go — данные чата, подготовленные для шаблонов.
// В базе сообщение одно, а выглядит у собеседников по-разному: у автора
// оно справа и с галочками, у получателя — слева. Поэтому шаблон
// получает не голое model.Message, а обёртку «глазами конкретного человека».

import "github.com/ncmapls/PetWeb/internal/model"

// Message — сообщение глазами пользователя, который смотрит на чат.
// Поля model.Message доступны в шаблоне напрямую: .Text, .Kind и т.д.
type Message struct {
	*model.Message
	Out  bool // моё сообщение — пузырь справа
	Read bool // собеседник его прочитал — две галочки вместо одной
}

// NewMessage готовит сообщение для пользователя meID.
// peerRead — до какого сообщения дочитал собеседник.
func NewMessage(m *model.Message, meID, peerRead int64) Message {
	return Message{Message: m, Out: m.SenderID == meID, Read: m.ID <= peerRead}
}

// NewMessages готовит для шаблона список сообщений.
func NewMessages(msgs []*model.Message, meID, peerRead int64) []Message {
	views := make([]Message, len(msgs))
	for i, m := range msgs {
		views[i] = NewMessage(m, meID, peerRead)
	}
	return views
}

// Dialog — строка списка чатов слева.
type Dialog struct {
	*model.Dialog
	Active bool // этот чат сейчас открыт — строка подсвечена
}

// NewDialogs готовит список чатов. activePeerID — с кем открыт чат
// (0 — ни с кем).
func NewDialogs(dialogs []*model.Dialog, activePeerID int64) []Dialog {
	views := make([]Dialog, len(dialogs))
	for i, d := range dialogs {
		views[i] = Dialog{Dialog: d, Active: d.Peer.ID == activePeerID}
	}
	return views
}

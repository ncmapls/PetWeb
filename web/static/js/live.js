// live.js — «живые» обновления без перезагрузки страницы.
//
// Сервер присылает события через Server-Sent Events (адрес /events,
// см. internal/server/events.go). В браузере их читает встроенный
// EventSource: он держит одно долгое соединение и сам переподключается,
// если оно оборвалось (например, сервер перезапустили).
//
// События:
//   message — новое сообщение (чужое или своё из другой вкладки);
//   read    — кто-то прочитал сообщения;
//   sync    — наше, «внутреннее»: соединение (пере)установлено — пора
//             догрузить то, что могло прийти, пока связи не было.
//
// Этот модуль сам обновляет список чатов слева, а chat.js подписывается
// через onLive и обновляет открытый чат.
import { fromHTML } from "./dom.js";

const listeners = { message: [], read: [], sync: [] };

// onLive подписывает функцию на событие ("message", "read" или "sync").
export function onLive(name, fn) {
  listeners[name].push(fn);
}

function emit(name, data) {
  for (const fn of listeners[name]) fn(data);
}

// activePeer — id собеседника в открытом чате ("" — чат не открыт).
function activePeer() {
  return document.querySelector(".chat")?.dataset.peerId || "";
}

// markActive подсвечивает строку открытого чата. Если он открыт
// и вкладку видно, сообщения читаются прямо сейчас — счётчик не нужен.
function markActive(item) {
  const active = item.dataset.peer === activePeer();
  item.classList.toggle("active", active);
  if (active && !document.hidden) item.querySelector(".unread")?.remove();
}

// putDialog ставит свежую строку списка чатов вместо старой. С новым
// сообщением строка переезжает наверх, как в Telegram.
function putDialog(list, chatId, html, toTop) {
  if (!html) return;
  const item = fromHTML(html).querySelector(".chat-item");
  markActive(item);
  const old = list.querySelector(`.chat-item[data-chat="${chatId}"]`);
  if (old && !toTop) {
    old.replaceWith(item);
    return;
  }
  old?.remove();
  list.querySelector(".sidebar-hint")?.remove();
  list.prepend(item);
}

// refreshDialogs заново загружает весь список чатов. Если ничего
// не изменилось, список не трогаем — иначе мигнули бы аватарки.
async function refreshDialogs(list) {
  try {
    const res = await fetch("/api/chats", { headers: { Accept: "application/json" } });
    if (res.redirected) { // сессия закончилась — сервер отправил на страницу входа
      location.href = res.url;
      return;
    }
    if (!res.ok) return;
    const { html } = await res.json();
    const fresh = document.createElement("template");
    fresh.innerHTML = html;
    fresh.content.querySelectorAll(".chat-item").forEach(markActive);
    if (fresh.innerHTML.trim() !== list.innerHTML.trim()) {
      list.replaceChildren(fresh.content);
    }
  } catch {
    // сети нет — обновим при следующем подключении
  }
}

// connect открывает поток событий.
function connect() {
  const source = new EventSource("/events");
  source.addEventListener("open", () => emit("sync"));
  for (const name of ["message", "read"]) {
    source.addEventListener(name, (e) => emit(name, JSON.parse(e.data)));
  }
  source.addEventListener("error", () => {
    // Обычный обрыв EventSource чинит сам. Но если сервер ответил
    // не потоком событий (например, сессия истекла и нас отправили на
    // /login), он сдаётся насовсем — тогда пробуем заново через 5 секунд.
    // "sync" заодно проверит сессию и, если что, отправит на вход.
    if (source.readyState === EventSource.CLOSED) {
      setTimeout(() => {
        emit("sync");
        connect();
      }, 5000);
    }
  });
}

export function initLive() {
  const list = document.getElementById("dialogs");
  if (!list || !window.EventSource) return;

  onLive("message", (e) => putDialog(list, e.chat, e.dialog, true));
  onLive("read", (e) => putDialog(list, e.chat, e.dialog, false));
  onLive("sync", () => refreshDialogs(list));
  connect();
}

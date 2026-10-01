// chat.js — открытый чат: связывает ленту (feed.js), поле ввода
// (composer.js), запись (recorder.js), панель эмодзи, стикеров и GIF
// (picker.js) и «живые» события (live.js).
//
// Что здесь происходит:
//   • новые сообщения приходят через live.js и сразу встают в ленту;
//   • если вкладку видно, сервер узнаёт, что они прочитаны;
//   • при прокрутке вверх догружается история;
//   • после обрыва связи догружается всё пропущенное;
//   • кнопка «вниз» возвращает к последним сообщениям.
import { el, fromHTML } from "./dom.js";
import { onLive } from "./live.js";
import { distanceFromBottom, insertMessages, markOutRead, prependMessages, scrollToBottom, updateDays } from "./feed.js";
import { initComposer } from "./composer.js";
import { initRecorder } from "./recorder.js";
import { initPicker } from "./picker.js";

// getJSON — GET-запрос за JSON к нашему серверу.
async function getJSON(url) {
  const res = await fetch(url, { headers: { Accept: "application/json" } });
  if (!res.ok || res.redirected) throw new Error("HTTP " + res.status);
  return res.json();
}

// messagesFrom превращает HTML от сервера в список элементов-сообщений.
function messagesFrom(html) {
  return [...fromHTML(html).children];
}

// lastId — id последнего сообщения в ленте, подходящего под selector.
function lastId(list, selector) {
  const all = list.querySelectorAll(selector);
  return all.length ? Number(all[all.length - 1].dataset.id) : 0;
}

// sendRead сообщает серверу, что входящие прочитаны, — но только если
// вкладку сейчас видно: сообщение, пришедшее в свёрнутое окно,
// прочитанным не считается, пока человек к нему не вернётся.
function sendRead(chat) {
  if (document.hidden) return;
  const upTo = lastId(chat.list, ".msg.in[data-id]");
  if (upTo <= chat.readUpTo) return;
  chat.readUpTo = upTo;
  fetch(chat.url + "/read", { method: "POST", body: new URLSearchParams({ up_to: upTo }) })
    .catch(() => { chat.readUpTo = 0; }); // не вышло — повторим при следующем случае
}

// catchUp догружает сообщения, пришедшие, пока вкладка была без связи,
// и обновляет галочки: собеседник мог за это время прочитать наши.
async function catchUp(chat) {
  try {
    const data = await getJSON(`${chat.url}/messages?after=${lastId(chat.list, ".msg[data-id]")}`);
    if (data.more) { // пропущено слишком много — проще перезагрузить страницу
      location.reload();
      return;
    }
    insertMessages(chat, messagesFrom(data.html));
    markOutRead(chat.list, data.peerRead);
    sendRead(chat);
  } catch {
    // нет связи — догрузим при следующем подключении
  }
}

// initHistory догружает старые сообщения, когда человек листает вверх.
// За верхом ленты следит IntersectionObserver: как только «датчик»
// (пустой div в начале ленты) оказывается ближе 600 px к видимой
// области, запрашиваем следующую порцию.
function initHistory(chat) {
  let more = chat.list.dataset.more === "true";
  if (!more) return;
  let loading = false;
  const sentinel = el("div", "history-sentinel");
  chat.list.prepend(sentinel);

  const observer = new IntersectionObserver(async ([entry]) => {
    if (!entry.isIntersecting || loading) return;
    loading = true;
    try {
      const first = chat.list.querySelector(".msg[data-id]");
      const data = await getJSON(`${chat.url}/messages?before=${first.dataset.id}`);
      more = data.more;
      prependMessages(chat, messagesFrom(data.html));
    } catch {
      await new Promise((r) => setTimeout(r, 3000)); // сеть сбоит — подождём перед новой попыткой
    }
    loading = false;
    // Наблюдение «переподключаем»: если датчик всё ещё виден (порция
    // оказалась короткой), observer сразу сообщит об этом снова.
    observer.unobserve(sentinel);
    if (more) observer.observe(sentinel);
    else sentinel.remove();
  }, { root: chat.scroller, rootMargin: "600px 0px 0px 0px" });
  observer.observe(sentinel);
}

// initScrollDown — круглая кнопка «вниз», как в Telegram: видна, когда
// ленту отлистали вверх. Счётчик на ней — сколько новых сообщений
// пришло, пока человек читал старые.
function initScrollDown(chat) {
  const button = chat.root.querySelector(".scroll-down");
  const badge = button.querySelector(".unread");
  let unseen = 0;
  chat.scroller.addEventListener("scroll", () => {
    button.hidden = distanceFromBottom(chat.scroller) < 300;
    if (button.hidden) {
      unseen = 0;
      badge.hidden = true;
    }
  }, { passive: true });
  button.addEventListener("click", () => scrollToBottom(chat.scroller, true));
  onLive("message", (e) => {
    if (e.peer !== chat.peerId || button.hidden) return;
    unseen++;
    badge.textContent = String(unseen);
    badge.hidden = false;
  });
}

export function initChat() {
  const root = document.querySelector(".chat");
  if (!root) return;

  const chat = {
    root,
    peerId: Number(root.dataset.peerId),
    url: "/chat/" + encodeURIComponent(root.dataset.peer),
    scroller: root.querySelector(".chat-scroll"),
    list: root.querySelector("#messages"),
    readUpTo: 0,
  };
  // Всё, что было на странице при открытии, сервер уже отметил прочитанным.
  chat.readUpTo = lastId(chat.list, ".msg.in[data-id]");

  updateDays(chat.list);
  initHistory(chat);
  initScrollDown(chat);
  const send = initComposer(chat);
  initRecorder(chat, send);
  initPicker(chat, send);

  onLive("message", (e) => {
    if (e.peer !== chat.peerId || !e.html) return;
    insertMessages(chat, messagesFrom(e.html));
    sendRead(chat);
  });
  onLive("read", (e) => {
    if (e.peer === chat.peerId && e.readUpTo) markOutRead(chat.list, e.readUpTo);
  });
  onLive("sync", () => catchUp(chat));
  document.addEventListener("visibilitychange", () => sendRead(chat));
}

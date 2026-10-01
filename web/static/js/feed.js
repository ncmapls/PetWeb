// feed.js — лента сообщений открытого чата: вставка сообщений,
// плашки с датами, прокрутка и галочки «прочитано».
//
// Контейнер прокрутки (.chat-scroll) в CSS «перевёрнут»
// (flex-direction: column-reverse). У такого контейнера прокрутка
// отсчитывается от НИЗА: scrollTop = 0 — в самом низу, а чем выше,
// тем больше отрицательное значение. Что это даёт:
//   • чат сразу открывается на последних сообщениях;
//   • когда сверху догружается история или картинка, лента не прыгает:
//     расстояние до низа не меняется.
// А вот когда новое сообщение добавляется снизу, а человек в это время
// читает что-то выше, ленту нужно подвинуть вручную — это делает
// insertMessages.
import { el } from "./dom.js";

// NEAR_BOTTOM — насколько (в пикселях) можно отлистать вверх и всё ещё
// считаться «внизу»: тогда лента прокручивается за новыми сообщениями.
const NEAR_BOTTOM = 80;

// distanceFromBottom — сколько пикселей до самого низа ленты.
export function distanceFromBottom(scroller) {
  return Math.abs(scroller.scrollTop);
}

// scrollToBottom прокручивает ленту к последним сообщениям.
export function scrollToBottom(scroller, smooth = false) {
  scroller.scrollTo({ top: 0, behavior: smooth ? "smooth" : "auto" });
}

// exists проверяет, есть ли уже в ленте сообщение с таким data-id.
function exists(list, node) {
  return node.dataset.id && list.querySelector(`.msg[data-id="${node.dataset.id}"]`);
}

// insertMessages добавляет сообщения в конец ленты. nodes — элементы
// .msg из HTML сервера. Сообщение, которое уже есть, пропускается:
// своё сообщение приходит дважды — в ответе на отправку и через /events.
// «Отправляющиеся» сообщения (.pending) всегда остаются в самом низу.
export function insertMessages(chat, nodes) {
  const { list, scroller } = chat;
  const atBottom = distanceFromBottom(scroller) < NEAR_BOTTOM;
  const heightBefore = scroller.scrollHeight;
  const firstPending = list.querySelector(".msg.pending");
  let added = 0;
  for (const node of nodes) {
    if (!node.matches?.(".msg") || exists(list, node)) continue;
    list.insertBefore(node, firstPending); // firstPending = null — просто в конец
    added++;
  }
  if (!added) return;
  list.querySelector(".chat-empty")?.remove();
  updateDays(list);
  if (atBottom) {
    scrollToBottom(scroller);
  } else {
    // Человек читает историю: сдвигаем ленту на высоту добавленного,
    // чтобы текст перед глазами остался на месте.
    scroller.scrollTop -= scroller.scrollHeight - heightBefore;
  }
}

// prependMessages добавляет более старые сообщения в начало ленты.
// Прокрутку трогать не нужно: она отсчитывается от низа (см. выше).
export function prependMessages(chat, nodes) {
  const first = chat.list.querySelector(".msg");
  for (const node of nodes) {
    if (node.matches?.(".msg") && !exists(chat.list, node)) {
      chat.list.insertBefore(node, first);
    }
  }
  updateDays(chat.list);
}

// appendPending добавляет в конец ленты «отправляющееся» сообщение
// и прокручивает вниз: своё сообщение человек должен увидеть сразу.
export function appendPending(chat, node) {
  chat.list.querySelector(".chat-empty")?.remove();
  chat.list.append(node);
  updateDays(chat.list);
  scrollToBottom(chat.scroller);
}

// markOutRead ставит две галочки своим сообщениям до upTo включительно.
export function markOutRead(list, upTo) {
  for (const msg of list.querySelectorAll(".msg.out[data-id]:not(.is-read)")) {
    if (Number(msg.dataset.id) <= upTo) msg.classList.add("is-read");
  }
}

// ---------- Плашки с датой ----------

const dayFormat = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "long" });
const dayYearFormat = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "long", year: "numeric" });

// dayLabel — подпись плашки: «Сегодня», «Вчера», «12 марта», «12 марта 2025».
// Даты считаются в часовом поясе браузера — как у человека на часах.
function dayLabel(date) {
  const today = new Date();
  const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1);
  if (date.toDateString() === today.toDateString()) return "Сегодня";
  if (date.toDateString() === yesterday.toDateString()) return "Вчера";
  const format = date.getFullYear() === today.getFullYear() ? dayFormat : dayYearFormat;
  return format.format(date).replace(/\s*г\.$/, ""); // «12 марта 2025 г.» → «12 марта 2025»
}

// updateDays расставляет плашки с датой перед первым сообщением каждого
// дня. Вызывается после каждой вставки: старые плашки убираются
// и расставляются заново — так проще, чем выяснять, куда именно
// попали новые сообщения. Время отправки берётся из data-time.
export function updateDays(list) {
  list.querySelectorAll(".day").forEach((day) => day.remove());
  let previous = "";
  for (const msg of list.querySelectorAll(".msg[data-time]")) {
    const date = new Date(Number(msg.dataset.time) * 1000);
    const key = date.toDateString();
    if (key !== previous) {
      const day = el("div", "day");
      day.append(el("span", "", dayLabel(date)));
      msg.before(day);
      previous = key;
    }
  }
}

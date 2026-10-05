// pow.js — защита форм входа и регистрации от ботов.
//
// У таких форм есть атрибут data-pow ("login" или "register"). Как только
// страница открылась, браузер берёт у сервера задачку (GET /challenge)
// и решает её в фоновом потоке (pow-worker.js), пока человек вводит
// логин и пароль. Решение кладётся в скрытые поля формы, а сервер
// проверяет его вместе с паролем (internal/server/bots.go).
//
// Если нажать кнопку раньше, чем задачка решена, форма подождёт —
// на кнопке будет «Проверка…». Обычно ждать не приходится вовсе.
//
// Сама кнопка приходит с сервера выключенной (disabled) и включается
// здесь: иначе форму можно было бы отправить в первые мгновения, пока
// этот скрипт ещё грузится, — без решения, и сервер бы её отклонил.
//
// Задачка одноразовая и действует 2 часа, поэтому новая берётся,
// если страница была открыта больше часа или вернулась кнопкой «Назад».
import { el } from "./dom.js";

const REFRESH_MS = 60 * 60 * 1000; // через сколько брать новую задачку — с запасом до конца срока

// solve решает задачку в фоновом потоке и возвращает ответ (строку с числом).
function solve({ nonce, bits }) {
  return new Promise((resolve, reject) => {
    const worker = new Worker("/static/js/pow-worker.js");
    worker.onmessage = (e) => {
      worker.terminate();
      resolve(e.data);
    };
    worker.onerror = (e) => {
      worker.terminate();
      reject(e);
    };
    worker.postMessage({ nonce, bits });
  });
}

// showAlert показывает ошибку над кнопкой формы.
function showAlert(form, text) {
  let alert = form.querySelector(".alert");
  if (!alert) {
    alert = el("div", "alert");
    alert.setAttribute("role", "alert");
    form.querySelector("button[type=submit]").before(alert);
  }
  alert.textContent = text;
}

// protect подключает защиту к одной форме.
function protect(form) {
  const button = form.querySelector("button[type=submit]");
  const label = button.textContent;
  const { challenge, pow } = form.elements; // скрытые поля из partials/bot_check.html
  let ready = null;  // промис: задачка получена и решена
  let takenAt = 0;   // когда взяли задачку
  let round = 0;     // номер задачки: ответ на старую, уже ненужную, не запишется
  let sending = false;

  // prepare берёт новую задачку и решает её.
  const prepare = () => {
    const current = ++round;
    takenAt = Date.now();
    challenge.value = pow.value = "";
    ready = fetch("/challenge?for=" + form.dataset.pow)
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error("HTTP " + res.status))))
      .then(async (task) => {
        const answer = await solve(task);
        if (current !== round) return; // пока решали, уже взяли новую задачку
        challenge.value = task.token;
        pow.value = answer;
      });
    ready.catch(() => {}); // ошибку покажем, когда человек нажмёт кнопку
  };

  const setBusy = (busy) => {
    form.classList.toggle("is-loading", busy);
    button.textContent = busy ? "Проверка…" : label;
  };

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (sending) return; // второе нажатие Enter, пока ждём, — не отправляем дважды
    sending = true;
    if (Date.now() - takenAt > REFRESH_MS) prepare();
    setBusy(true);
    try {
      await ready;
    } catch {
      sending = false;
      setBusy(false);
      showAlert(form, "Не получилось проверить, что вы не робот. Проверьте интернет и нажмите ещё раз.");
      prepare();
      return;
    }
    form.submit(); // submit() не вызывает событие submit снова — форма просто уходит
  });

  // Страница вернулась кнопкой «Назад» из кэша браузера: её задачка,
  // скорее всего, уже использована — берём новую.
  window.addEventListener("pageshow", (e) => {
    if (!e.persisted) return;
    sending = false;
    setBusy(false);
    prepare();
  });

  prepare();
  button.disabled = false; // защита готова — форму можно отправлять
}

export function initPow() {
  document.querySelectorAll("form[data-pow]").forEach(protect);
}

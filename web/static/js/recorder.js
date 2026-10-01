// recorder.js — запись голосовых сообщений и видеокружков.
//
// Запись делает MediaRecorder — встроенный в браузер «диктофон».
// Звук и картинку даёт getUserMedia: браузер спросит разрешение на
// микрофон (и камеру — для кружка). Браузеры дают доступ к ним только
// на https:// или на localhost — с телефона по адресу вида
// http://192.168.… запись работать не будет.
//
// Во время записи голосового анализатор громкости (Web Audio API)
// 10 раз в секунду замеряет уровень звука. Из этих замеров получается
// «волна» — столбики в пузыре голосового, как в Telegram.
import { el } from "./dom.js";
import { formatDuration } from "./format.js";
import { showError } from "./composer.js";

// Предельная длительность записи в секундах; дойдя до неё, запись
// отправляется сама. Кружок — до минуты, как в Telegram.
const MAX_SECONDS = { voice: 10 * 60, circle: 60 };
const BARS = 48; // столбиков в «волне» голосового
const LIVE_BARS = 32; // столбиков в живой «волне» во время записи

// Форматы в порядке предпочтения: берём первый, который умеет браузер.
// Chrome и Firefox пишут WebM или Ogg, Safari — MP4.
const TYPES = {
  voice: ["audio/webm;codecs=opus", "audio/ogg;codecs=opus", "audio/mp4", "audio/webm"],
  circle: ["video/webm;codecs=vp9,opus", "video/webm;codecs=vp8,opus", "video/webm", "video/mp4"],
};

// Что спрашивать у браузера: для кружка — ещё и фронтальную камеру.
const CONSTRAINTS = {
  voice: { audio: true },
  circle: { audio: true, video: { facingMode: "user", width: { ideal: 480 }, height: { ideal: 480 } } },
};

// extension — расширение файла записи по её типу (нужно только для имени).
function extension(type) {
  if (type.includes("webm")) return ".webm";
  if (type.includes("ogg")) return ".ogg";
  if (type.includes("mp4")) return ".mp4";
  return "";
}

// createMeter подключает к потоку анализатор громкости (Web Audio API).
function createMeter(stream) {
  const Context = window.AudioContext || window.webkitAudioContext;
  if (!Context) return null;
  const context = new Context();
  context.resume(); // на случай, если браузер создал его «на паузе»
  const analyser = context.createAnalyser();
  analyser.fftSize = 1024;
  context.createMediaStreamSource(stream).connect(analyser);
  const samples = new Uint8Array(analyser.fftSize);
  const levels = [];

  return {
    levels,
    // sample замеряет громкость прямо сейчас. Звук — это колебания около
    // «тишины» (значение 128); их среднеквадратичный размах (RMS)
    // и есть громкость.
    sample() {
      analyser.getByteTimeDomainData(samples);
      let sum = 0;
      for (const v of samples) sum += ((v - 128) / 128) ** 2;
      levels.push(Math.sqrt(sum / samples.length));
    },
    // waveform сжимает все замеры в bars столбиков (на каждом отрезке
    // берём самый громкий), делит на громкость самого громкого столбика
    // и записывает каждый цифрой 0–9 — в таком виде «волну» хранит сервер.
    waveform(bars) {
      if (!levels.length) return "";
      const peaks = [];
      for (let i = 0; i < bars; i++) {
        const from = Math.floor((i * levels.length) / bars);
        const to = Math.max(from + 1, Math.floor(((i + 1) * levels.length) / bars));
        peaks.push(Math.max(...levels.slice(from, to)));
      }
      const top = Math.max(...peaks) || 1;
      return peaks.map((p) => Math.round((p / top) * 9)).join("");
    },
    close() {
      context.close();
    },
  };
}

// initRecorder оживляет кнопки записи. send — функция отправки из composer.js.
export function initRecorder(chat, send) {
  // Старый браузер без записи — кнопки так и останутся скрытыми.
  if (!navigator.mediaDevices?.getUserMedia || !window.MediaRecorder) return;

  const form = chat.root.querySelector("#composer");
  const bar = form.querySelector(".composer-bar");
  const panel = form.querySelector(".recorder");
  const time = panel.querySelector(".rec-time");
  const wave = panel.querySelector(".rec-wave");
  const viewfinder = chat.root.querySelector(".circle-rec");
  const preview = viewfinder.querySelector("video");
  const ring = viewfinder.querySelector(".circle-ring circle");
  const ringLength = 2 * Math.PI * ring.r.baseVal.value;
  ring.style.strokeDasharray = String(ringLength);
  let session = null; // текущая запись или null

  for (const button of form.querySelectorAll("[data-record]")) {
    button.hidden = false;
    button.addEventListener("click", () => start(button.dataset.record));
  }
  panel.querySelector('[data-rec="cancel"]').addEventListener("click", () => stop(false));
  panel.querySelector('[data-rec="send"]').addEventListener("click", () => stop(true));
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && session) stop(false);
  });

  // start включает микрофон (и камеру) и начинает запись. kind — "voice" или "circle".
  async function start(kind) {
    if (session) return;
    let stream;
    try {
      stream = await navigator.mediaDevices.getUserMedia(CONSTRAINTS[kind]);
    } catch (err) {
      const device = kind === "voice" ? "микрофону" : "камере";
      showError(chat, err.name === "NotAllowedError"
        ? `Нет доступа к ${device} — разрешите его в настройках браузера`
        : `Не удалось включить запись: ${err.message || err.name}`);
      return;
    }

    const mimeType = TYPES[kind].find((t) => MediaRecorder.isTypeSupported(t)) || "";
    const recorder = new MediaRecorder(stream, { mimeType, audioBitsPerSecond: 64000, videoBitsPerSecond: 1_000_000 });
    const chunks = [];
    recorder.addEventListener("dataavailable", (e) => {
      if (e.data.size) chunks.push(e.data);
    });
    recorder.addEventListener("error", () => {
      showError(chat, "Запись прервалась");
      stop(false);
    });
    recorder.start(1000); // отдавать данные кусками раз в секунду

    session = {
      kind,
      stream,
      recorder,
      chunks,
      started: performance.now(),
      meter: kind === "voice" ? createMeter(stream) : null,
    };
    session.timer = setInterval(tick, 100);

    // Вместо поля ввода — панель записи.
    bar.hidden = true;
    panel.hidden = false;
    form.classList.add("is-recording");
    wave.replaceChildren(...Array.from({ length: LIVE_BARS }, () => el("span")));
    if (kind === "circle") {
      preview.srcObject = stream;
      preview.play().catch(() => {});
      viewfinder.hidden = false;
    }
    tick();
  }

  // tick обновляет таймер, живую «волну» и кольцо кружка.
  function tick() {
    const seconds = (performance.now() - session.started) / 1000;
    time.textContent = formatDuration(seconds);
    if (session.meter) {
      session.meter.sample();
      const recent = session.meter.levels.slice(-LIVE_BARS);
      [...wave.children].forEach((span, i) => {
        const level = recent[i - (LIVE_BARS - recent.length)] || 0;
        span.style.height = Math.min(100, 12 + level * 400) + "%";
      });
    }
    if (session.kind === "circle") {
      ring.style.strokeDashoffset = String(ringLength * (1 - seconds / MAX_SECONDS.circle));
    }
    if (seconds >= MAX_SECONDS[session.kind]) stop(true);
  }

  // stop заканчивает запись: sendIt — отправить её или выбросить.
  // Файл собирается из кусков в обработчике "stop": MediaRecorder
  // отдаёт последний кусок данных только после остановки.
  function stop(sendIt) {
    const s = session;
    if (!s) return;
    session = null;
    clearInterval(s.timer);
    const duration = Math.round((performance.now() - s.started) / 1000);

    const finish = () => {
      s.stream.getTracks().forEach((track) => track.stop()); // гасим микрофон и камеру
      s.meter?.close();
      if (!sendIt) return;
      if (duration < 1) {
        showError(chat, "Запись слишком короткая");
        return;
      }
      const type = s.recorder.mimeType || s.chunks[0]?.type || "";
      const file = new File(s.chunks, s.kind + extension(type), { type });
      send({ kind: s.kind, file, duration, waveform: s.meter ? s.meter.waveform(BARS) : "" });
    };
    if (s.recorder.state === "inactive") {
      finish(); // запись уже остановилась сама (например, из-за ошибки)
    } else {
      s.recorder.addEventListener("stop", finish, { once: true });
      s.recorder.stop();
    }

    panel.hidden = true;
    bar.hidden = false;
    viewfinder.hidden = true;
    preview.srcObject = null;
    form.classList.remove("is-recording");
    ring.style.strokeDashoffset = String(ringLength);
  }
}

// players.js — проигрывание голосовых и видеокружков.
//
// Обработчики висят на всём документе (делегирование событий), а не на
// каждом сообщении: так они работают и для сообщений, пришедших позже,
// «на лету». Одновременно играет только одна запись: запустили новую —
// предыдущая встаёт на паузу.
import { formatDuration } from "./format.js";

// mediaLength — длительность записи в секундах. У записей из Chrome
// браузер часто не знает длительность, пока не дослушает до конца
// (duration = Infinity), поэтому запасной вариант — data-duration,
// которую сохранил сервер.
function mediaLength(media, box) {
  return Number.isFinite(media.duration) && media.duration > 0 ? media.duration : Number(box.dataset.duration) || 0;
}

// ---------- Голосовые ----------

// bindVoice подключает к голосовому кнопку «играть/пауза», закрашивание
// столбиков по мере проигрывания и время. Вызывается при первом нажатии.
function bindVoice(voice, audio) {
  const bars = [...voice.querySelectorAll(".voice-wave span")];
  const time = voice.querySelector(".voice-time");
  const paint = () => {
    const length = mediaLength(audio, voice);
    const played = length ? Math.round((audio.currentTime / length) * bars.length) : 0;
    bars.forEach((bar, i) => bar.classList.toggle("played", i < played));
    // Пока играет — текущая позиция, иначе — вся длительность.
    time.textContent = formatDuration(audio.paused && !audio.currentTime ? length : audio.currentTime);
  };
  audio.addEventListener("play", () => voice.classList.add("playing"));
  audio.addEventListener("pause", () => voice.classList.remove("playing"));
  audio.addEventListener("timeupdate", paint);
  audio.addEventListener("ended", () => {
    audio.currentTime = 0;
    paint();
  });
  voice.dataset.bound = "1";
}

// voiceAudio возвращает <audio> голосового, при первом обращении подключая его.
function voiceAudio(voice) {
  const audio = voice.querySelector("audio");
  if (!voice.dataset.bound) bindVoice(voice, audio);
  return audio;
}

// seekVoice перематывает голосовое на место клика по «волне».
function seekVoice(voice, wave, clientX) {
  const audio = voiceAudio(voice);
  const rect = wave.getBoundingClientRect();
  const ratio = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width));
  audio.currentTime = ratio * mediaLength(audio, voice);
  if (audio.paused) audio.play().catch(() => {});
}

// ---------- Кружки ----------

// bindCircle подключает к кружку кольцо прогресса и оставшееся время.
// Кольцо обновляется через requestAnimationFrame — плавно, каждый кадр.
function bindCircle(circle, video) {
  const ring = circle.querySelector(".circle-ring circle");
  const time = circle.querySelector(".circle-time");
  const ringLength = 2 * Math.PI * ring.r.baseVal.value;
  ring.style.strokeDasharray = String(ringLength);
  let frame = 0;
  const paint = () => {
    const length = mediaLength(video, circle);
    const progress = length ? Math.min(1, video.currentTime / length) : 0;
    ring.style.strokeDashoffset = String(ringLength * (1 - progress));
    circle.classList.toggle("has-progress", video.currentTime > 0);
    time.textContent = formatDuration(video.currentTime ? length - video.currentTime : length);
    if (!video.paused) frame = requestAnimationFrame(paint);
  };
  video.addEventListener("play", () => {
    circle.classList.add("playing");
    frame = requestAnimationFrame(paint);
  });
  video.addEventListener("pause", () => {
    circle.classList.remove("playing");
    cancelAnimationFrame(frame);
    paint();
  });
  video.addEventListener("ended", () => {
    video.currentTime = 0;
    paint();
  });
  circle.dataset.bound = "1";
}

// toggle запускает запись или ставит её на паузу.
function toggle(media) {
  if (media.paused) media.play().catch(() => {});
  else media.pause();
}

export function initPlayers() {
  document.addEventListener("click", (e) => {
    const play = e.target.closest(".voice-play");
    if (play) {
      toggle(voiceAudio(play.closest(".voice")));
      return;
    }
    const wave = e.target.closest(".voice-wave");
    if (wave) {
      seekVoice(wave.closest(".voice"), wave, e.clientX);
      return;
    }
    const circle = e.target.closest(".circle");
    if (circle) {
      const video = circle.querySelector("video");
      if (!circle.dataset.bound) bindCircle(circle, video);
      toggle(video);
    }
  });

  // Событие play не всплывает, поэтому ловим его на фазе погружения
  // (третий аргумент true). Живое видео с камеры (srcObject) не трогаем.
  document.addEventListener("play", (e) => {
    for (const media of document.querySelectorAll("audio, video")) {
      if (media !== e.target && !media.paused && !media.srcObject) media.pause();
    }
  }, true);
}

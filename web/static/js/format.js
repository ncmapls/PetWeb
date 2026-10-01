// format.js — как показывать людям длительность и размер файла.
// Те же правила есть на сервере (internal/view/funcs.go) — для того,
// что рисуют шаблоны; здесь — для того, что рисует сам JS.

// formatDuration: 7 → "0:07", 65 → "1:05", 3723 → "1:02:03".
export function formatDuration(seconds) {
  const s = Math.max(0, Math.floor(seconds || 0));
  const h = Math.floor(s / 3600);
  const m = Math.floor(s / 60) % 60;
  const sec = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${sec}` : `${m}:${sec}`;
}

// formatSize: 850 → "850 Б", 1536 → "1,5 КБ", 15728640 → "15 МБ".
export function formatSize(bytes) {
  const units = ["Б", "КБ", "МБ", "ГБ"];
  let value = bytes;
  let i = 0;
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i++;
  }
  if (i === 0) return `${bytes} Б`;
  const text = value >= 10 ? String(Math.round(value)) : value.toFixed(1).replace(/\.0$/, "");
  return text.replace(".", ",") + " " + units[i];
}

// forms.js — улучшения форм: превью аватара, автозагрузка фото,
// подтверждение удаления и счётчик символов.
import { el } from "./dom.js";

// Превью аватара: сразу показываем выбранную картинку в круге,
// ещё до отправки формы. createObjectURL создаёт локальную ссылку на файл.
function initAvatarPreview() {
  document.querySelectorAll("input[type=file][data-preview]").forEach((input) => {
    const box = document.getElementById(input.dataset.preview);
    if (!box) return;
    input.addEventListener("change", () => {
      const file = input.files[0];
      if (!file) return;
      const img = el("img");
      img.src = URL.createObjectURL(file);
      img.alt = "";
      box.replaceChildren(img);
      // Выбран новый аватар — галочка «удалить текущий» больше не нужна.
      const remove = input.form.querySelector("[name=remove_avatar]");
      if (remove) remove.checked = false;
    });
  });
}

// Кнопка «Добавить фото»: форма отправляется сама, как только выбраны файлы.
function initAutoSubmit() {
  document.querySelectorAll("input[type=file][data-autosubmit]").forEach((input) => {
    input.addEventListener("change", () => {
      if (!input.files.length) return;
      input.form.classList.add("is-loading");
      input.form.submit();
    });
  });
}

// Подтверждение перед опасными действиями (удаление фото):
// текст вопроса берётся из атрибута data-confirm формы.
function initConfirm() {
  document.querySelectorAll("form[data-confirm]").forEach((form) => {
    form.addEventListener("submit", (e) => {
      if (!window.confirm(form.dataset.confirm)) e.preventDefault();
    });
  });
}

// Счётчик символов под полем «О себе»: «123 / 500».
function initCounters() {
  document.querySelectorAll(".counter[data-for]").forEach((counter) => {
    const field = document.getElementById(counter.dataset.for);
    if (!field) return;
    const update = () => { counter.textContent = field.value.length + " / " + field.maxLength; };
    field.addEventListener("input", update);
    update();
  });
}

export function initForms() {
  initAvatarPreview();
  initAutoSubmit();
  initConfirm();
  initCounters();
}

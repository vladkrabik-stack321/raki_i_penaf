(() => {
  "use strict";

  const form = document.getElementById("setupForm");
  const errorEl = document.getElementById("setupError");
  const submit = document.getElementById("setupSubmit");
  const token = new URLSearchParams(window.location.hash.slice(1)).get("token")
    || new URLSearchParams(window.location.search).get("token")
    || "";

  function showError(message) {
    errorEl.textContent = message;
    errorEl.hidden = false;
  }

  if (!token) {
    showError("Откройте ссылку для настройки из логов сервера: в ней есть одноразовый токен.");
    submit.disabled = true;
  }

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    errorEl.hidden = true;

    if (!token) {
      showError("Откройте ссылку для настройки из логов сервера: в ней есть одноразовый токен.");
      return;
    }

    const data = new FormData(form);
    const username = String(data.get("username") || "").trim().toLowerCase();
    const password = String(data.get("password") || "");
    const confirm = String(data.get("password_confirm") || "");

    if (!/^[a-z0-9._-]{3,40}$/.test(username)) {
      showError("Логин: от 3 до 40 символов, только латиница, цифры, точка, дефис и подчёркивание");
      return;
    }
    if (password.length < 10) {
      showError("Пароль должен быть не короче 10 символов");
      return;
    }
    if (password !== confirm) {
      showError("Пароли не совпадают");
      return;
    }

    submit.disabled = true;
    submit.textContent = "Создаём…";
    try {
      const response = await fetch("/api/v1/setup", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token, username, password }),
      });
      const payload = await response.json().catch(() => ({}));
      if (!response.ok) {
        throw new Error(payload.error || "Не удалось создать администратора");
      }
      window.location.replace("/admin");
    } catch (error) {
      showError(error.message || "Не удалось создать администратора");
      submit.disabled = false;
      submit.textContent = "Создать администратора";
    }
  });
})();

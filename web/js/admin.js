/* Раки в Пене – admin panel logic */
(() => {
  "use strict";

  const $ = (selector, root = document) => root.querySelector(selector);
  const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));

  const STATUS = {
    pending_confirmation: { label: "Ждёт подтверждения", cls: "is-new" },
    awaiting_payment: { label: "Ожидает оплаты", cls: "is-new" },
    confirmed: { label: "Подтверждён", cls: "is-progress" },
    preparing: { label: "Готовится", cls: "is-progress" },
    ready: { label: "Готов", cls: "is-ready" },
    ready_for_pickup: { label: "Готов к выдаче", cls: "is-ready" },
    out_for_delivery: { label: "В доставке", cls: "is-ready" },
    completed: { label: "Выполнен", cls: "is-done" },
    cancelled: { label: "Отменён", cls: "is-cancel" },
  };
  const ROLES = { admin: "Администратор", manager: "Менеджер" };
  const PAYMENTS = { unpaid: "Не оплачен", paid: "Оплачен", refunded: "Возврат" };
  const SECTION_META = {
    dashboard: { title: "Обзор", subtitle: "Сводка по заказам и меню" },
    orders: { title: "Заказы", subtitle: "Управление и статусы" },
    "new-order": { title: "Новый заказ", subtitle: "Создание заказа вручную" },
    products: { title: "Меню", subtitle: "Блюда, цены и варианты" },
    categories: { title: "Категории", subtitle: "Структура меню" },
    staff: { title: "Сотрудники", subtitle: "Доступы и роли" },
    settings: { title: "Настройки", subtitle: "Контакты и доставка" },
    backup: { title: "Резервная копия", subtitle: "Снимок базы данных" },
  };
  const ACCESS = {
    dashboard: ["admin"],
    orders: ["admin"],
    "new-order": ["admin", "manager"],
    products: ["admin", "manager"],
    categories: ["admin"],
    staff: ["admin"],
    settings: ["admin"],
    backup: ["admin"],
  };

  const state = {
    me: null,
    section: "dashboard",
    categories: [],
    categoryOptions: [],
    products: [],
    orders: [],
    staff: [],
    settings: null,
    editingProductId: null,
    editingStaffId: null,
    currentOrder: null,
    editingStaffUsername: "",
    categoryId: null,
    toastTimer: null,
    searchTimer: null,
    builder: {
      products: [],
      query: "",
      draft: [],
    },
  };

  /* ---------- helpers ---------- */

  function escapeHtml(value) {
    return String(value == null ? "" : value).replace(/[&<>"']/g, (ch) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
    }[ch]));
  }

  function money(kopecks) {
    return `${new Intl.NumberFormat("ru-RU").format(Math.round((Number(kopecks) || 0) / 100))} ₽`;
  }

  function formatDate(value) {
    if (!value) return "–";
    const iso = String(value).includes("T") ? String(value) : String(value).replace(" ", "T") + "Z";
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return String(value);
    return new Intl.DateTimeFormat("ru-RU", {
      day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit",
    }).format(date);
  }

  function toast(message) {
    const el = $("#toast");
    el.textContent = message;
    el.hidden = false;
    requestAnimationFrame(() => el.classList.add("is-visible"));
    clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(() => {
      el.classList.remove("is-visible");
      setTimeout(() => { el.hidden = true; }, 220);
    }, 3000);
  }

  class ApiError extends Error {
    constructor(message, status) {
      super(message);
      this.status = status;
    }
  }

  async function api(path, options = {}) {
    const opts = {
      method: options.method || "GET",
      credentials: "same-origin",
      headers: { Accept: "application/json" },
    };
    if (options.body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(options.body);
    }
    let response;
    try {
      response = await fetch(path, opts);
    } catch {
      throw new ApiError("Сервер недоступен. Проверьте соединение.", 0);
    }
    let data = null;
    try { data = await response.json(); } catch { /* empty */ }
    if (!response.ok) {
      if (response.status === 401 && !path.endsWith("/login")) handleUnauthorized();
      throw new ApiError((data && data.error) || "Ошибка запроса", response.status);
    }
    return data;
  }

  function handleUnauthorized() {
    if (!state.me) return;
    state.me = null;
    showLogin("Сессия истекла. Войдите снова.");
  }

  function statusBadge(status) {
    const meta = STATUS[status] || { label: status, cls: "is-cancel" };
    return `<span class="badge ${meta.cls}">${escapeHtml(meta.label)}</span>`;
  }

  function sourceBadge(source) {
    const isWebsite = source === "website";
    return `<span class="source-badge ${isWebsite ? "is-website" : "is-admin"}">${isWebsite ? "Сайт" : "Панель"}</span>`;
  }

  function sizeToken(name) {
    const match = String(name || "").match(/\b(XXXL|XXL|XL|L|M)\b/);
    return match ? match[1] : "";
  }

  function variantBadge(variant) {
    const size = sizeToken(variant && variant.name);
    if (size) return { label: size, cls: "size-" + size.toLowerCase(), isSize: true };
    const weight = String((variant && variant.weight) || "").trim();
    const name = String((variant && variant.name) || "").trim();
    const label = weight || name || "Порция";
    const lower = label.toLowerCase();
    let cls = "unit-portion";
    if (/кг|гр|(^|[^а-яё])г($|[^а-яё])/i.test(lower)) cls = "unit-weight";
    else if (/мл|литр|(^|[^а-яё])л($|[^а-яё])/i.test(lower)) cls = "unit-volume";
    return { label, cls, isSize: false };
  }

  function variantBadgeSpan(badge) {
    return `<span class="variant-badge ${badge.cls}">${escapeHtml(badge.label)}</span>`;
  }

  function variantDisplay(variant) {
    const name = String((variant && variant.name) || "").trim();
    const weight = String((variant && variant.weight) || "").trim();
    const badge = variantBadge(variant);
    if (!badge.isSize) {
      return { badge, title: name.toLowerCase() === badge.label.toLowerCase() ? "" : name };
    }
    let rest = name.replace(badge.label, "").replace(/^[\s—–\-·|]+/, "").trim();
    rest = rest.replace(/^\(([^)]*)\)\s*(?:[—–·\-]\s*)?/, "$1 · ");
    rest = rest.replace(/\s*[—–]\s*/g, " · ").replace(/\s*·\s*/g, " · ").replace(/^\s*·\s*|\s*·\s*$/g, "").trim();
    if (weight && !rest.toLowerCase().includes(weight.toLowerCase())) {
      rest = rest ? `${rest} · ${weight}` : weight;
    }
    return { badge, title: rest };
  }

  function openDialog(id) {
    const dialog = document.getElementById(id);
    if (dialog && !dialog.open) dialog.showModal();
  }
  function closeDialog(dialog) {
    if (dialog && dialog.open) dialog.close();
  }

  /* ---------- auth ---------- */

  function showLogin(message) {
    $("#app").hidden = true;
    $("#loginScreen").hidden = false;
    const errorEl = $("#loginError");
    if (message) { errorEl.textContent = message; errorEl.hidden = false; }
    else errorEl.hidden = true;
    setTimeout(() => $("#loginForm").elements.username.focus(), 40);
  }

  function showApp() {
    $("#loginScreen").hidden = true;
    $("#app").hidden = false;
    $("#userName").textContent = state.me.display_name || state.me.username;
    $("#userRole").textContent = ROLES[state.me.role] || state.me.role;
    $("#userAvatar").textContent = (state.me.display_name || state.me.username || "A").trim().charAt(0).toUpperCase();
    $$("#sideNav .nav-item").forEach((item) => {
      item.hidden = !(item.dataset.roles || "").split(" ").includes(state.me.role);
    });
    const hash = location.hash.replace("#", "");
    const fallback = state.me.role === "manager" ? "new-order" : "dashboard";
    showSection(ACCESS[hash]?.includes(state.me.role) ? hash : fallback);
  }

  async function handleLogin(event) {
    event.preventDefault();
    const form = event.currentTarget;
    const errorEl = $("#loginError");
    errorEl.hidden = true;
    const button = $("#loginSubmit");
    button.disabled = true;
    button.textContent = "Входим…";
    try {
      const me = await api("/api/v1/admin/login", {
        method: "POST",
        body: {
          username: form.elements.username.value.trim(),
          password: form.elements.password.value,
        },
      });
      state.me = me;
      form.reset();
      showApp();
      toast("Добро пожаловать, " + (me.display_name || me.username));
    } catch (error) {
      errorEl.textContent = error.message;
      errorEl.hidden = false;
    } finally {
      button.disabled = false;
      button.textContent = "Войти";
    }
  }

  async function handleLogout() {
    try { await api("/api/v1/admin/logout", { method: "POST" }); } catch { /* ignore */ }
    state.me = null;
    location.hash = "";
    showLogin();
  }

  /* ---------- navigation ---------- */

  function showSection(section) {
    if (!state.me) return;
    if (!ACCESS[section] || !ACCESS[section].includes(state.me.role)) {
      section = state.me.role === "manager" ? "new-order" : "dashboard";
    }
    state.section = section;
    const meta = SECTION_META[section];
    $("#pageTitle").textContent = meta.title;
    $("#pageSubtitle").textContent = meta.subtitle;
    $$("#sideNav .nav-item").forEach((item) => {
      item.classList.toggle("is-active", item.dataset.section === section);
    });
    $$(".page").forEach((page) => { page.hidden = page.id !== "page-" + section; });
    $("#sidebar").classList.remove("is-open");

    if (section === "dashboard") loadDashboard();
    else if (section === "orders") loadOrders();
    else if (section === "new-order") loadNewOrderSection();
    else if (section === "products") loadProductsSection();
    else if (section === "categories") loadCategoriesSection();
    else if (section === "staff") loadStaff();
    else if (section === "settings") loadSettings();
  }

  function navigate(section) {
    if (location.hash === "#" + section) showSection(section);
    else location.hash = section;
  }

  /* ---------- dashboard ---------- */

  async function loadDashboard() {
    try {
      const data = await api("/api/v1/admin/dashboard");
      const s = data.stats;
      $("#dashboardStats").innerHTML = `
        <div class="stat-card">
          <p class="stat-label">Заказы сегодня</p>
          <p class="stat-value">${s.orders_today}</p>
          <p class="stat-sub">всего за всё время: ${s.orders_total}</p>
        </div>
        <div class="stat-card">
          <p class="stat-label">Ждут подтверждения</p>
          <p class="stat-value">${s.orders_new}</p>
          <p class="stat-sub">новые и неоплаченные</p>
        </div>
        <div class="stat-card">
          <p class="stat-label">Выручка сегодня</p>
          <p class="stat-value">${money(s.revenue_today)}</p>
          <p class="stat-sub">всего: ${money(s.completed_revenue)}</p>
        </div>
        <div class="stat-card">
          <p class="stat-label">Средний чек</p>
          <p class="stat-value">${money(s.average_order)}</p>
          <p class="stat-sub">блюд в меню: ${s.products_available} / ${s.products_total}</p>
        </div>`;

      const badge = $("#newOrdersBadge");
      badge.textContent = String(s.orders_new);
      badge.hidden = s.orders_new === 0;

      const recent = data.recent_orders || [];
      $("#recentOrders").innerHTML = recent.length ? `
        <table class="mini-table">
          <tbody>
            ${recent.map((order) => `
              <tr data-order="${order.id}">
                <td class="mini-code">${escapeHtml(order.public_code)}</td>
                <td>${escapeHtml(order.customer_name)}<div class="mini-muted">${formatDate(order.created_at)}</div></td>
                <td class="mini-right">${money(order.total)}</td>
                <td class="mini-right">${statusBadge(order.status)}</td>
              </tr>`).join("")}
          </tbody>
        </table>` : `<p class="table-empty">За последний месяц заказов нет</p>`;

      const top = data.top_products || [];
      $("#topProducts").innerHTML = top.length ? `
        <div class="top-list">
          ${top.map((item, index) => `
            <div class="top-item">
              <span class="top-rank">${String(index + 1).padStart(2, "0")}</span>
              <span class="top-name">${escapeHtml(item.name)}</span>
              <span class="top-qty"><strong>${item.quantity}</strong> шт · ${money(item.revenue)}</span>
            </div>`).join("")}
        </div>` : `<p class="table-empty">Статистика появится после первых заказов</p>`;
    } catch (error) {
      toast(error.message);
    }
  }

  /* ---------- categories ---------- */

  function computeLeafOptions() {
    const parentIds = new Set(state.categoryOptions.map((c) => c.parent_id).filter(Boolean));
    return state.categoryOptions.filter((c) => !parentIds.has(c.id));
  }

  async function loadCategories(renderTable = false) {
    try {
      const data = await api("/api/v1/admin/categories");
      state.categories = data.categories || [];
      state.categoryOptions = data.options || [];
      populateCategorySelects();
      if (renderTable) renderCategoriesTable();
      return true;
    } catch (error) {
      toast(error.message);
      return false;
    }
  }

  function populateCategorySelects() {
    const leaves = computeLeafOptions();
    const filter = $("#productCategoryFilter");
    const selectedFilter = filter.value;
    filter.innerHTML = `<option value="">Все категории</option>` +
      leaves.map((c) => `<option value="${c.id}">${escapeHtml(c.path)}</option>`).join("");
    if (leaves.some((c) => String(c.id) === selectedFilter)) filter.value = selectedFilter;

    const productSelect = $("#p_category");
    const selectedProduct = productSelect.value;
    productSelect.innerHTML = leaves.map((c) => `<option value="${c.id}">${escapeHtml(c.path)}</option>`).join("");
    if (leaves.some((c) => String(c.id) === selectedProduct)) productSelect.value = selectedProduct;
  }

  function populateParentSelect(excludeId) {
    const select = $("#c_parent");
    const roots = state.categoryOptions.filter((c) => !c.parent_id && c.id !== excludeId);
    select.innerHTML = `<option value="0">– верхний уровень –</option>` +
      roots.map((c) => `<option value="${c.id}">${escapeHtml(c.name)}</option>`).join("");
  }

  async function loadCategoriesSection() {
    const ok = await loadCategories(true);
    if (!ok) $("categoriesTable").querySelector("tbody").innerHTML = `<tr><td colspan="7" class="table-empty">Не удалось загрузить</td></tr>`;
    const addButton = $("#categoryAdd");
    if (state.me.role !== "admin") addButton.hidden = true;
  }

  function renderCategoriesTable() {
    const canEdit = state.me.role === "admin";
    const paths = new Map(state.categoryOptions.map((c) => [c.id, c.path]));
    const body = $("#categoriesTable").querySelector("tbody");
    if (!state.categories.length) {
      body.innerHTML = `<tr><td colspan="7" class="table-empty">Категорий пока нет</td></tr>`;
      return;
    }
    body.innerHTML = state.categories.map((category) => `
      <tr>
        <td><span class="cell-title">${escapeHtml(category.name)}</span>${category.description ? `<span class="cell-sub">${escapeHtml(category.description)}</span>` : ""}</td>
        <td>${escapeHtml(paths.get(category.id) || category.name)}</td>
        <td><code>${escapeHtml(category.slug)}</code></td>
        <td>${category.sort_order}</td>
        <td>${category.product_count}</td>
        <td>${category.active ? `<span class="badge is-done">Активна</span>` : `<span class="badge is-off">Выключена</span>`}</td>
        <td class="cell-actions">
          ${canEdit ? `
            <button class="row-btn" type="button" data-category-edit="${category.id}">Изменить</button>
            <button class="row-btn danger" type="button" data-category-delete="${category.id}">Удалить</button>` : "–"}
        </td>
      </tr>`).join("");
  }

  async function openCategoryEditor(categoryId) {
    const category = state.categories.find((c) => String(c.id) === String(categoryId));
    state.categoryId = category ? category.id : null;
    $("#categoryDialogTitle").textContent = category ? "Категория" : "Новая категория";
    $("#categoryForm").reset();
    populateParentSelect(category ? category.id : null);

    const parentSelect = $("#c_parent");
    const hasChildren = category ? state.categoryOptions.some((c) => c.parent_id === category.id) : false;
    parentSelect.disabled = hasChildren;
    if (category) {
      $("#c_name").value = category.name;
      $("#c_slug").value = category.slug;
      $("#c_parent").value = String(category.parent_id || 0);
      $("#c_description").value = category.description || "";
      $("#c_sort").value = category.sort_order;
      $("#c_active").checked = category.active;
    } else {
      $("#c_active").checked = true;
      $("#c_sort").value = 0;
    }
    openDialog("categoryDialog");
    setTimeout(() => $("#c_name").focus(), 40);
  }

  async function saveCategory(event) {
    event.preventDefault();
    const name = $("#c_name").value.trim();
    if (!name) { toast("Укажите название категории"); return; }
    const payload = {
      parent_id: Number($("#c_parent").value) || 0,
      name,
      slug: $("#c_slug").value.trim(),
      description: $("#c_description").value.trim(),
      sort_order: Number($("#c_sort").value) || 0,
      active: $("#c_active").checked,
    };
    try {
      if (state.categoryId) {
        await api(`/api/v1/admin/categories/${state.categoryId}`, { method: "PUT", body: payload });
      } else {
        await api("/api/v1/admin/categories", { method: "POST", body: payload });
      }
      closeDialog($("#categoryDialog"));
      toast("Категория сохранена");
      await loadCategories(true);
      await loadProducts();
    } catch (error) {
      toast(error.message);
    }
  }

  async function deleteCategory(categoryId) {
    const category = state.categories.find((c) => String(c.id) === String(categoryId));
    if (!category) return;
    if (!confirm(`Удалить категорию «${category.name}»?`)) return;
    try {
      await api(`/api/v1/admin/categories/${category.id}`, { method: "DELETE" });
      toast("Категория удалена");
      await loadCategories(true);
    } catch (error) {
      toast(error.message);
    }
  }

  /* ---------- products ---------- */

  async function loadProductsSection() {
    if (!state.categoryOptions.length) await loadCategories();
    $("#productAdd").hidden = state.me.role !== "admin";
    await loadProducts();
  }

  async function loadProducts() {
    const search = $("#productSearch").value.trim();
    const categoryId = $("#productCategoryFilter").value;
    const params = new URLSearchParams();
    if (search) params.set("q", search);
    if (categoryId) params.set("category_id", categoryId);
    const body = $("#productsTable").querySelector("tbody");
    body.innerHTML = `<tr><td colspan="6" class="table-empty">Загрузка…</td></tr>`;
    try {
      const products = await api("/api/v1/admin/products?" + params.toString());
      state.products = products || [];
      renderProductsTable();
    } catch (error) {
      body.innerHTML = `<tr><td colspan="6" class="table-empty">${escapeHtml(error.message)}</td></tr>`;
    }
  }

  function renderProductsTable() {
    const body = $("#productsTable").querySelector("tbody");
    const paths = new Map(state.categoryOptions.map((c) => [c.id, c.path]));
    const canEdit = state.me.role === "admin";
    if (!state.products.length) {
      body.innerHTML = `<tr><td colspan="6" class="table-empty">Ничего не найдено</td></tr>`;
      return;
    }
    body.innerHTML = state.products.map((product) => {
      const variants = Array.isArray(product.variants) ? product.variants : [];
      const availableVariants = variants.filter((v) => v.available !== false).length;
      return `
        <tr>
          <td>
            <span class="cell-title">${escapeHtml(product.name)}</span>
            <span class="cell-sub">${variants.length} ${variants.length === 1 ? "вариант" : "вариантов"} · доступно ${availableVariants}</span>
          </td>
          <td>${escapeHtml(paths.get(product.category_id) || product.category || "–")}</td>
          <td class="price-cell">${escapeHtml(product.price_display || money(product.price_min))}<small>${variants.map((v) => escapeHtml(v.name)).slice(0, 2).join(", ")}</small></td>
          <td>${product.available ? `<span class="badge is-done">В продаже</span>` : `<span class="badge is-off">Скрыто</span>`}</td>
          <td>${product.featured ? `<span class="badge is-ready">Хит</span>` : "–"}</td>
          <td class="cell-actions">
            ${canEdit ? `
              <button class="row-btn" type="button" data-product-edit="${product.id}">Изменить</button>
              <button class="row-btn danger" type="button" data-product-delete="${product.id}">Удалить</button>` : "–"}
          </td>
        </tr>`;
    }).join("");
  }

  function variantRowHTML(variant = {}) {
    const price = variant.price != null ? (Number(variant.price) / 100) : "";
    const badge = variantBadge({ name: variant.name || "", weight: variant.weight || "" });
    const hasBadge = Boolean(String(variant.name || "").trim() || String(variant.weight || "").trim());
    const kbju = variant.kbju || {};
    const kbjuValue = (key) => (kbju[key] != null ? kbju[key] : "");
    return `
      <div class="variant-item" data-variant-row data-id="${variant.id || ""}">
        <div class="variant-row">
          <div class="v-name-wrap">
            <span class="variant-badge ${badge.cls}" data-v-badge ${hasBadge ? "" : "hidden"}>${escapeHtml(badge.label)}</span>
            <input data-v-name placeholder="Название" value="${escapeHtml(variant.name || "")}" maxlength="120">
          </div>
          <input data-v-weight placeholder="Вес" value="${escapeHtml(variant.weight || "")}" maxlength="40">
          <input data-v-price type="number" min="0" step="0.01" placeholder="Цена, ₽" value="${price}">
          <label class="v-avail" title="Доступен"><input type="checkbox" data-v-available ${variant.available === false ? "" : "checked"}></label>
          <button class="icon-btn" type="button" data-v-remove title="Удалить вариант">×</button>
        </div>
        <div class="variant-kbju-row">
          <span class="variant-kbju-label">КБЖУ на 100 г</span>
          <input data-v-kbju="calories" type="number" min="0" step="0.001" placeholder="Ккал" value="${escapeHtml(kbjuValue("calories"))}">
          <input data-v-kbju="protein" type="number" min="0" step="0.001" placeholder="Белки, г" value="${escapeHtml(kbjuValue("protein"))}">
          <input data-v-kbju="fat" type="number" min="0" step="0.001" placeholder="Жиры, г" value="${escapeHtml(kbjuValue("fat"))}">
          <input data-v-kbju="carbs" type="number" min="0" step="0.001" placeholder="Углеводы, г" value="${escapeHtml(kbjuValue("carbs"))}">
        </div>
      </div>`;
  }

  function updateVariantBadge(row) {
    const badgeEl = row.querySelector("[data-v-badge]");
    if (!badgeEl) return;
    const name = row.querySelector("[data-v-name]").value;
    const weight = row.querySelector("[data-v-weight]").value;
    if (!name.trim() && !weight.trim()) {
      badgeEl.hidden = true;
      return;
    }
    const badge = variantBadge({ name, weight });
    badgeEl.className = `variant-badge ${badge.cls}`;
    badgeEl.textContent = badge.label;
    badgeEl.hidden = false;
  }

  function addVariantRow(variant) {
    const container = $("#variantRows");
    container.insertAdjacentHTML("beforeend", variantRowHTML(variant));
    if (!container.children.length) container.insertAdjacentHTML("beforeend", variantRowHTML());
  }

  function updateImagePreview() {
    const url = $("#p_image").value.trim();
    const preview = $("#p_image_preview");
    if (url) {
      preview.hidden = false;
      preview.querySelector("img").src = url;
    } else {
      preview.hidden = true;
      preview.querySelector("img").removeAttribute("src");
    }
  }

  function openProductEditor(productId) {
    if (state.me.role !== "admin") return;
    const product = state.products.find((p) => String(p.id) === String(productId));
    state.editingProductId = product ? product.id : null;
    $("#productForm").reset();
    $("#productDialogTitle").textContent = product ? "Блюдо" : "Новое блюдо";
    $("#productDialogEyebrow").textContent = product ? product.category || "Меню" : "Меню";
    $("#productFormNote").textContent = product ? `ID ${product.id}` : "";

    $("#p_name").value = product ? product.name : "";
    $("#p_description").value = product ? product.description || "" : "";
    $("#p_badge").value = product ? product.badge || "" : "";
    $("#p_sort").value = product ? product.sort_order || 0 : 0;
    $("#p_available").checked = product ? product.available !== false : true;
    $("#p_featured").checked = product ? Boolean(product.featured) : false;
    $("#p_image").value = product ? product.image_url || "" : "";
    $("#p_image_file").value = "";
    $("#p_preparations").value = product && product.preparation_options ? product.preparation_options.join("\n") : "";
    updateImagePreview();

    populateCategorySelects();
    if (product && product.category_id) $("#p_category").value = String(product.category_id);

    const rows = $("#variantRows");
    rows.innerHTML = "";
    const variants = product && product.variants && product.variants.length ? product.variants : [{}];
    variants.forEach((variant) => addVariantRow(variant));

    openDialog("productDialog");
    setTimeout(() => $("#p_name").focus(), 40);
  }

  function collectVariants() {
    return $$("[data-variant-row]").map((row) => {
      const name = row.querySelector("[data-v-name]").value.trim();
      const weight = row.querySelector("[data-v-weight]").value.trim();
      const priceRub = Number(row.querySelector("[data-v-price]").value) || 0;
      const available = row.querySelector("[data-v-available]").checked;
      const id = Number(row.dataset.id) || 0;
      const kbju = {};
      let hasKBJU = false;
      for (const key of ["calories", "protein", "fat", "carbs"]) {
        const raw = row.querySelector(`[data-v-kbju="${key}"]`).value.trim();
        if (raw !== "") hasKBJU = true;
        kbju[key] = raw === "" ? NaN : Number(raw.replace(",", "."));
      }
      return {
        id,
        name: name || "Порция",
        weight,
        price: Math.round(priceRub * 100),
        available,
        sale_mode: "",
        sort_order: 0,
        kbju: hasKBJU ? kbju : null,
      };
    }).filter((variant) => variant.price > 0 || variant.name !== "Порция");
  }

  async function saveProduct(event) {
    event.preventDefault();
    const name = $("#p_name").value.trim();
    const categoryId = Number($("#p_category").value);
    if (!name) { toast("Укажите название блюда"); return; }
    if (!categoryId) { toast("Выберите категорию"); return; }
    const variants = collectVariants();
    if (!variants.length) { toast("Добавьте хотя бы один вариант с ценой"); return; }
    if (variants.some((variant) => variant.price < 0)) { toast("Цена не может быть отрицательной"); return; }
    if (variants.some((variant) => variant.kbju && Object.values(variant.kbju).some((value) => !Number.isFinite(value) || value < 0))) {
      toast("Заполните все четыре значения КБЖУ или оставьте поля пустыми");
      return;
    }

    const payload = {
      category_id: categoryId,
      name,
      description: $("#p_description").value.trim(),
      price_min: 0,
      price_max: 0,
      image_url: $("#p_image").value.trim(),
      badge: $("#p_badge").value.trim(),
      available: $("#p_available").checked,
      featured: $("#p_featured").checked,
      sort_order: Number($("#p_sort").value) || 0,
      variants,
      preparations: $("#p_preparations").value.split("\n").map((line) => line.trim()).filter(Boolean),
    };

    const button = $("#productSave");
    button.disabled = true;
    button.textContent = "Сохраняем…";
    $("#productFormNote").textContent = "Сохранение…";
    try {
      if (state.editingProductId) {
        await api(`/api/v1/admin/products/${state.editingProductId}`, { method: "PUT", body: payload });
      } else {
        await api("/api/v1/admin/products", { method: "POST", body: payload });
      }
      closeDialog($("#productDialog"));
      toast("Блюдо сохранено");
      await loadProducts();
    } catch (error) {
      $("#productFormNote").textContent = error.message;
      toast(error.message);
    } finally {
      button.disabled = false;
      button.textContent = "Сохранить";
    }
  }

  async function deleteProduct(productId) {
    if (state.me.role !== "admin") return;
    const product = state.products.find((p) => String(p.id) === String(productId));
    if (!product) return;
    if (!confirm(`Удалить «${product.name}» из меню?`)) return;
    try {
      await api(`/api/v1/admin/products/${product.id}`, { method: "DELETE" });
      toast("Блюдо удалено");
      await loadProducts();
    } catch (error) {
      toast(error.message);
    }
  }

  async function uploadProductImage() {
    const input = $("#p_image_file");
    const file = input.files && input.files[0];
    if (!file) { toast("Выберите файл изображения"); return; }
    const button = $("#p_image_upload");
    button.disabled = true;
    button.textContent = "Загрузка…";
    try {
      const formData = new FormData();
      formData.append("file", file);
      const response = await fetch("/api/v1/admin/upload", {
        method: "POST",
        body: formData,
        credentials: "same-origin",
      });
      let data = null;
      try { data = await response.json(); } catch { /* ignore */ }
      if (!response.ok) {
        if (response.status === 401) handleUnauthorized();
        throw new Error((data && data.error) || "Не удалось загрузить файл");
      }
      $("#p_image").value = data.url;
      updateImagePreview();
      toast("Изображение загружено");
    } catch (error) {
      toast(error.message);
    } finally {
      button.disabled = false;
      button.textContent = "Загрузить";
    }
  }

  /* ---------- orders ---------- */

  async function loadOrders() {
    const status = $("#orderStatusFilter").value;
    const search = $("#orderSearch").value.trim();
    const params = new URLSearchParams({ limit: "200" });
    if (status && status !== "all") params.set("status", status);
    if (search) params.set("q", search);
    const body = $("#ordersTable").querySelector("tbody");
    body.innerHTML = `<tr><td colspan="7" class="table-empty">Загрузка…</td></tr>`;
    try {
      const orders = await api("/api/v1/admin/orders?" + params.toString());
      state.orders = orders || [];
      renderOrdersTable();
    } catch (error) {
      body.innerHTML = `<tr><td colspan="7" class="table-empty">${escapeHtml(error.message)}</td></tr>`;
    }
  }

  function renderOrdersTable() {
    const body = $("#ordersTable").querySelector("tbody");
    if (!state.orders.length) {
      body.innerHTML = `<tr><td colspan="7" class="table-empty">Заказов не найдено</td></tr>`;
      return;
    }
    const canDelete = state.me && state.me.role === "admin";
    body.innerHTML = state.orders.map((order) => `
      <tr data-order="${order.id}">
        <td><span class="cell-title">${escapeHtml(order.public_code)}</span>${sourceBadge(order.source)}</td>
        <td>${formatDate(order.created_at)}</td>
        <td>${escapeHtml(order.customer_name)}<span class="cell-sub">${escapeHtml(order.phone)}</span></td>
        <td>${order.fulfillment === "pickup" ? "Самовывоз" : "Доставка"}</td>
        <td class="price-cell">${money(order.total)}</td>
        <td>${statusBadge(order.status)}</td>
        <td class="cell-actions">
          <button class="row-btn" type="button" data-order-open="${order.id}">Открыть</button>
          ${canDelete ? `<button class="row-btn danger" type="button" data-order-delete="${order.id}">Удалить</button>` : ""}
        </td>
      </tr>`).join("");
  }

  async function deleteOrder(order) {
    if (!order || !state.me || state.me.role !== "admin") return false;
    if (!confirm(`Удалить заказ ${order.public_code}? Это действие нельзя отменить.`)) return false;
    try {
      await api(`/api/v1/admin/orders/${order.id}`, { method: "DELETE" });
      if (state.currentOrder && String(state.currentOrder.id) === String(order.id)) {
        state.currentOrder = null;
      }
      toast("Заказ удалён");
      return true;
    } catch (error) {
      toast(error.message);
      return false;
    }
  }

  async function openOrder(orderId) {
    const detail = $("#orderDetail");
    const orderDelete = $("#orderDelete");
    state.currentOrder = null;
    if (orderDelete) orderDelete.hidden = true;
    detail.innerHTML = `<p class="table-empty">Загрузка…</p>`;
    $("#orderDialogTitle").textContent = "Заказ";
    openDialog("orderDialog");
    try {
      const data = await api(`/api/v1/admin/orders/${orderId}`);
      state.currentOrder = data.order;
      renderOrderDetail(data.order, data.history || []);
      $("#orderDialogTitle").textContent = "Заказ " + data.order.public_code;
      if (orderDelete && state.me && state.me.role === "admin") orderDelete.hidden = false;
    } catch (error) {
      detail.innerHTML = `<p class="table-empty">${escapeHtml(error.message)}</p>`;
    }
  }

  function renderOrderDetail(order, history) {
    const detail = $("#orderDetail");
    const payment = order.payment_method === "online" ? "Онлайн" : "При получении";
    const fulfillment = order.fulfillment === "pickup" ? "Самовывоз" : "Доставка";
    detail.innerHTML = `
      <div class="order-detail-grid">
        <div>
          <div class="order-block order-status-badge">${statusBadge(order.status)}</div>
          <div class="order-block">
            <h3>Клиент</h3>
            <dl class="order-info">
              <dt>Имя</dt><dd>${escapeHtml(order.customer_name)}</dd>
              <dt>Телефон</dt><dd><a href="tel:${escapeHtml(order.phone.replace(/[^\d+]/g, ""))}">${escapeHtml(order.phone)}</a></dd>
              <dt>Получение</dt><dd>${fulfillment}</dd>
              ${order.address ? `<dt>Адрес</dt><dd>${escapeHtml(order.address)}</dd>` : ""}
              ${order.comment ? `<dt>Комментарий</dt><dd>${escapeHtml(order.comment)}</dd>` : ""}
              <dt>Оплата</dt><dd>${payment} · ${PAYMENTS[order.payment_status] || order.payment_status}</dd>
              <dt>Источник</dt><dd>${sourceBadge(order.source)}</dd>
              <dt>Создан</dt><dd>${formatDate(order.created_at)}</dd>
            </dl>
          </div>
          <div class="order-block">
            <h3>Состав заказа</h3>
            <table class="order-items">
              <thead><tr><th>Блюдо</th><th class="num">Кол-во</th><th class="num">Цена</th><th class="num">Сумма</th></tr></thead>
              <tbody>
                ${(order.items || []).map((item) => `
                  <tr>
                    <td>${escapeHtml(item.name)}${item.variant_name ? `<br><small>${escapeHtml(item.variant_name)}</small>` : ""}${item.preparation ? `<br><small>${escapeHtml(item.preparation)}</small>` : ""}</td>
                    <td class="num">${item.quantity}</td>
                    <td class="num">${money(item.unit_price)}</td>
                    <td class="num">${money(item.line_total)}</td>
                  </tr>`).join("")}
              </tbody>
            </table>
            <div class="order-total"><span>Итого</span><strong>${money(order.total)}</strong></div>
          </div>
        </div>
        <div>
          <div class="order-block">
            <h3>Статус</h3>
            <div class="status-editor">
              <label>Статус заказа
                <select id="orderStatusSelect">
                  ${Object.entries(STATUS).map(([value, meta]) => `<option value="${value}" ${value === order.status ? "selected" : ""}>${meta.label}</option>`).join("")}
                </select>
              </label>
              <label>Оплата
                <select id="orderPaymentStatus">
                  ${Object.entries(PAYMENTS).map(([value, label]) => `<option value="${value}" ${value === order.payment_status ? "selected" : ""}>${label}</option>`).join("")}
                </select>
              </label>
              <button class="btn btn-primary btn-sm" type="button" id="orderStatusSave">Сохранить статус</button>
            </div>
          </div>
          <div class="order-block">
            <h3>История</h3>
            <div class="history-list">
              ${history.length ? history.map((item) => `
                <div class="history-item">
                  <span class="history-dot"></span>
                  <div>
                    <strong>${item.old_status ? `${STATUS[item.old_status]?.label || item.old_status} → ` : ""}${STATUS[item.new_status]?.label || item.new_status}</strong>
                    <span>${formatDate(item.created_at)} · ${escapeHtml(item.changed_by)}</span>
                  </div>
                </div>`).join("") : `<p class="hint">История пуста</p>`}
            </div>
          </div>
        </div>
      </div>`;

    $("#orderStatusSave").addEventListener("click", async () => {
      const status = $("#orderStatusSelect").value;
      const paymentStatus = $("#orderPaymentStatus").value;
      const button = $("#orderStatusSave");
      button.disabled = true;
      button.textContent = "Сохраняем…";
      try {
        await api(`/api/v1/admin/orders/${order.id}/status`, {
          method: "PATCH",
          body: { status, payment_status: paymentStatus },
        });
        toast("Статус заказа обновлён");
        await openOrder(order.id);
        await loadOrders();
        if (state.section === "dashboard") loadDashboard();
      } catch (error) {
        toast(error.message);
      } finally {
        button.disabled = false;
        button.textContent = "Сохранить статус";
      }
    });
  }

  /* ---------- new order ---------- */

  function updateNewOrderRoleUI() {
    const isAdmin = state.me.role === "admin";
    $("#newOrderGoOrders").hidden = !isAdmin;
    $("#newOrderSuccessNote").textContent = isAdmin
      ? "Заказ сохранён и доступен в разделе «Заказы»."
      : "Заказ сохранён. Управлять заказами может только администратор.";
  }

  async function loadNewOrderSection() {
    const list = $("#builderProducts");
    list.innerHTML = `<p class="table-empty">Загрузка меню…</p>`;
    try {
      const [categories, products] = await Promise.all([
        api("/api/v1/admin/categories"),
        api("/api/v1/admin/products"),
      ]);
      state.categoryOptions = categories.options || [];
      state.builder.products = (products || []).filter((product) => product.available);
      renderBuilderProducts();
    } catch (error) {
      list.innerHTML = `<p class="table-empty">${escapeHtml(error.message)}</p>`;
    }
    updateNewOrderRoleUI();
    renderDraft();
    toggleAddressRow();
  }

  function renderBuilderProducts() {
    const container = $("#builderProducts");
    const query = state.builder.query.trim().toLowerCase();
    const products = state.builder.products.filter((product) => {
      if (!query) return true;
      return [product.name, product.category, product.group, product.description].join(" ").toLowerCase().includes(query);
    });
    if (!products.length) {
      container.innerHTML = `<p class="table-empty">${query ? "Ничего не найдено" : "В меню нет доступных позиций"}</p>`;
      return;
    }
    container.innerHTML = products.map((product) => {
      const variants = (product.variants || []).filter((variant) => variant.available !== false);
      return `
        <div class="builder-product">
          <div class="builder-product-info">
            <span class="cell-title">${escapeHtml(product.name)}</span>
            <span class="cell-sub">${escapeHtml(product.category || "Меню")}</span>
          </div>
          <div class="builder-variants">
            ${variants.length ? variants.map((variant) => {
              const display = variantDisplay(variant);
              return `
              <button class="builder-variant" type="button" data-builder-add="${product.id}" data-variant="${variant.id}">
                <span class="builder-variant-top">${variantBadgeSpan(display.badge)}${display.title ? `<span class="builder-variant-title">${escapeHtml(display.title)}</span>` : ""}</span>
                <strong>${money(variant.price)}</strong>
              </button>`;
            }).join("") : `<span class="hint">нет в наличии</span>`}
          </div>
        </div>`;
    }).join("");
  }

  function addDraftItem(productId, variantId) {
    const product = state.builder.products.find((p) => String(p.id) === String(productId));
    const variant = product ? (product.variants || []).find((v) => String(v.id) === String(variantId)) : null;
    if (!product || !variant || variant.available === false) return;
    const existing = state.builder.draft.find((line) => line.variant_id === variant.id);
    if (existing) {
      existing.quantity = Math.min(99, existing.quantity + 1);
    } else {
      state.builder.draft.push({
        variant_id: variant.id,
        product_name: product.name,
        variant_name: variant.name,
        price: variant.price,
        quantity: 1,
      });
    }
    renderDraft();
  }

  function draftTotal() {
    return state.builder.draft.reduce((sum, line) => sum + line.price * line.quantity, 0);
  }

  function renderDraft() {
    const draft = state.builder.draft;
    const count = draft.reduce((sum, line) => sum + line.quantity, 0);
    $("#orderDraftCount").textContent = count === 1 ? "1 позиция" : `${count} позиций`;
    $("#orderDraftTotal").textContent = money(draftTotal());
    const container = $("#orderDraft");
    if (!draft.length) {
      container.innerHTML = `<p class="table-empty">Добавьте блюда из меню</p>`;
      return;
    }
    container.innerHTML = draft.map((line, index) => {
      const display = variantDisplay({ name: line.variant_name });
      return `
      <div class="draft-row">
        <div class="draft-info">
          <span class="cell-title">${escapeHtml(line.product_name)}</span>
          <span class="cell-sub draft-variant">${variantBadgeSpan(display.badge)}${display.title ? `<span>${escapeHtml(display.title)}</span>` : ""}<span class="draft-variant-price">${money(line.price)}</span></span>
        </div>
        <div class="draft-qty">
          <button type="button" data-draft-dec="${index}" aria-label="Уменьшить">−</button>
          <span>${line.quantity}</span>
          <button type="button" data-draft-inc="${index}" aria-label="Увеличить">+</button>
        </div>
        <strong class="draft-sum">${money(line.price * line.quantity)}</strong>
        <button class="draft-remove" type="button" data-draft-remove="${index}" aria-label="Удалить позицию">×</button>
      </div>`;
    }).join("");
  }

  function toggleAddressRow() {
    const pickup = $("#o_fulfillment").value === "pickup";
    $("#o_address_row").hidden = pickup;
    $("#o_address").required = !pickup;
  }

  function resetNewOrderForm() {
    state.builder.draft = [];
    $("#newOrderForm").reset();
    $("#o_fulfillment").value = "delivery";
    toggleAddressRow();
    renderDraft();
    $("#newOrderForm").hidden = false;
    $("#newOrderSuccess").hidden = true;
    updateNewOrderRoleUI();
    setTimeout(() => $("#o_name").focus(), 40);
  }

  async function submitNewOrder(event) {
    event.preventDefault();
    if (!state.builder.draft.length) { toast("Добавьте хотя бы одну позицию"); return; }
    const name = $("#o_name").value.trim();
    const phone = $("#o_phone").value.trim();
    const fulfillment = $("#o_fulfillment").value;
    const address = $("#o_address").value.trim();
    const comment = $("#o_comment").value.trim();
    if (name.length < 2) { toast("Укажите имя клиента"); return; }
    if ((phone.match(/\d/g) || []).length < 10) { toast("Укажите корректный телефон"); return; }
    if (fulfillment === "delivery" && !address) { toast("Укажите адрес доставки"); return; }

    const button = $("#newOrderSubmit");
    button.disabled = true;
    button.textContent = "Создаём…";
    try {
      const result = await api("/api/v1/admin/orders", {
        method: "POST",
        body: {
          customer_name: name,
          phone,
          fulfillment,
          address: fulfillment === "delivery" ? address : "",
          comment,
          payment_method: "on_delivery",
          items: state.builder.draft.map((line) => ({
            variant_id: line.variant_id,
            quantity: line.quantity,
          })),
        },
      });
      $("#successCode").textContent = result.public_code;
      $("#successTotal").textContent = money(result.total);
      updateNewOrderRoleUI();
      $("#newOrderForm").hidden = true;
      $("#newOrderSuccess").hidden = false;
      state.builder.draft = [];
      $("#newOrderForm").reset();
      $("#o_fulfillment").value = "delivery";
      toggleAddressRow();
      renderDraft();
      toast("Заказ создан");
    } catch (error) {
      toast(error.message);
    } finally {
      button.disabled = false;
      button.textContent = "Создать заказ";
    }
  }

  /* ---------- staff ---------- */

  async function loadStaff() {
    const body = $("#staffTable").querySelector("tbody");
    body.innerHTML = `<tr><td colspan="6" class="table-empty">Загрузка…</td></tr>`;
    try {
      const staff = await api("/api/v1/admin/staff");
      state.staff = staff || [];
      body.innerHTML = state.staff.map((user) => `
        <tr>
          <td><span class="cell-title">${escapeHtml(user.username)}</span></td>
          <td>${escapeHtml(user.display_name || "–")}</td>
          <td>${ROLES[user.role] || user.role}</td>
          <td>${user.active ? `<span class="badge is-done">Активен</span>` : `<span class="badge is-off">Отключён</span>`}</td>
          <td>${formatDate(user.created_at)}</td>
          <td class="cell-actions"><button class="row-btn" type="button" data-staff-edit="${user.id}">Изменить</button></td>
        </tr>`).join("");
    } catch (error) {
      body.innerHTML = `<tr><td colspan="6" class="table-empty">${escapeHtml(error.message)}</td></tr>`;
    }
  }

  function openStaffEditor(staffId) {
    const user = state.staff.find((s) => String(s.id) === String(staffId));
    state.editingStaffId = user ? user.id : null;
    state.editingStaffUsername = user ? user.username : "";
    $("#staffDialogTitle").textContent = user ? "Сотрудник" : "Новый сотрудник";
    $("#staffForm").reset();
    $("#s_password").required = !user;
    $("#s_password_hint").textContent = user ? "оставьте пустым, чтобы не менять" : "минимум 8 символов";
    $("#s_active_row").hidden = !user;
    $("#s_username").disabled = Boolean(user);

    if (user) {
      $("#s_username").value = user.username;
      $("#s_display").value = user.display_name || "";
      $("#s_role").value = user.role;
      if (!$("#s_role").value) $("#s_role").value = "manager";
      $("#s_active").checked = user.active;
      const isSelf = user.username === state.me.username;
      $("#s_role").disabled = isSelf;
      $("#s_active").disabled = isSelf;
    } else {
      $("#s_active").checked = true;
      $("#s_role").value = "manager";
      $("#s_role").disabled = false;
      $("#s_active").disabled = false;
    }
    openDialog("staffDialog");
    setTimeout(() => $("#s_username").focus(), 40);
  }

  async function saveStaff(event) {
    event.preventDefault();
    const username = $("#s_username").value.trim();
    const displayName = $("#s_display").value.trim();
    const password = $("#s_password").value;
    const role = $("#s_role").value;
    const active = $("#s_active").checked;

    if (!state.editingStaffId) {
      if (username.length < 3) { toast("Логин должен быть не короче 3 символов"); return; }
      if (password.length < 10) { toast("Пароль должен быть не короче 10 символов"); return; }
    }
    try {
      if (state.editingStaffId) {
        const payload = { display_name: displayName, role, active };
        if (password) payload.password = password;
        await api(`/api/v1/admin/staff/${state.editingStaffId}`, { method: "PATCH", body: payload });
        if (state.editingStaffUsername === state.me.username) state.me.display_name = displayName;
      } else {
        await api("/api/v1/admin/staff", {
          method: "POST",
          body: { username, display_name: displayName, password, role },
        });
      }
      closeDialog($("#staffDialog"));
      toast("Сотрудник сохранён");
      await loadStaff();
      if (state.me) {
        $("#userName").textContent = state.me.display_name || state.me.username;
      }
    } catch (error) {
      toast(error.message);
    }
  }

  /* ---------- settings ---------- */

  async function loadSettings() {
    try {
      const settings = await api("/api/v1/admin/settings");
      state.settings = settings;
      const form = $("#settingsForm");
      Object.entries(settings).forEach(([key, value]) => {
        if (form.elements[key]) form.elements[key].value = value || "";
      });
    } catch (error) {
      toast(error.message);
    }
  }

  async function saveSettings(event) {
    event.preventDefault();
    const form = event.currentTarget;
    const button = $("#settingsSave");
    button.disabled = true;
    button.textContent = "Сохраняем…";
    try {
      const payload = {};
      Object.keys(state.settings || {}).forEach((key) => {
        payload[key] = form.elements[key] ? form.elements[key].value.trim() : "";
      });
      await api("/api/v1/admin/settings", { method: "PUT", body: payload });
      toast("Настройки сохранены – они появятся на сайте после обновления страницы");
    } catch (error) {
      toast(error.message);
    } finally {
      button.disabled = false;
      button.textContent = "Сохранить настройки";
    }
  }

  /* ---------- events ---------- */

  function bindEvents() {
    $("#loginForm").addEventListener("submit", handleLogin);
    $("#logoutBtn").addEventListener("click", handleLogout);
    $("#orderStatusFilter").addEventListener("change", loadOrders);
    $("#ordersRefresh").addEventListener("click", loadOrders);
    $("#orderSearch").addEventListener("input", () => {
      clearTimeout(state.searchTimer);
      state.searchTimer = setTimeout(loadOrders, 280);
    });

    $("#builderSearch").addEventListener("input", (event) => {
      state.builder.query = event.currentTarget.value;
      clearTimeout(state.searchTimer);
      state.searchTimer = setTimeout(renderBuilderProducts, 120);
    });
    $("#builderProducts").addEventListener("click", (event) => {
      const button = event.target.closest("[data-builder-add]");
      if (!button) return;
      addDraftItem(button.dataset.builderAdd, button.dataset.variant);
    });
    $("#orderDraft").addEventListener("click", (event) => {
      const dec = event.target.closest("[data-draft-dec]");
      const inc = event.target.closest("[data-draft-inc]");
      const remove = event.target.closest("[data-draft-remove]");
      if (dec) {
        const index = Number(dec.dataset.draftDec);
        const line = state.builder.draft[index];
        if (!line) return;
        line.quantity -= 1;
        if (line.quantity <= 0) state.builder.draft.splice(index, 1);
        renderDraft();
      } else if (inc) {
        const line = state.builder.draft[Number(inc.dataset.draftInc)];
        if (!line) return;
        line.quantity = Math.min(99, line.quantity + 1);
        renderDraft();
      } else if (remove) {
        state.builder.draft.splice(Number(remove.dataset.draftRemove), 1);
        renderDraft();
      }
    });
    $("#o_fulfillment").addEventListener("change", toggleAddressRow);
    $("#newOrderForm").addEventListener("submit", submitNewOrder);
    $("#newOrderAgain").addEventListener("click", resetNewOrderForm);

    $("#productSearch").addEventListener("input", () => {
      clearTimeout(state.searchTimer);
      state.searchTimer = setTimeout(loadProducts, 280);
    });
    $("#productCategoryFilter").addEventListener("change", loadProducts);
    $("#productAdd").addEventListener("click", () => openProductEditor(null));
    $("#productForm").addEventListener("submit", saveProduct);
    $("#p_image").addEventListener("input", updateImagePreview);
    $("#p_image_upload").addEventListener("click", uploadProductImage);
    $("#p_image_file").addEventListener("change", () => {
      const file = $("#p_image_file").files[0];
      if (file) {
        const url = URL.createObjectURL(file);
        const preview = $("#p_image_preview");
        preview.hidden = false;
        preview.querySelector("img").src = url;
      }
    });
    $("#variantAdd").addEventListener("click", () => addVariantRow());

    $("#categoryAdd").addEventListener("click", () => openCategoryEditor(null));
    $("#categoryForm").addEventListener("submit", saveCategory);

    $("#staffAdd").addEventListener("click", () => openStaffEditor(null));
    $("#staffForm").addEventListener("submit", saveStaff);

    $("#settingsForm").addEventListener("submit", saveSettings);

    $("#sideNav").addEventListener("click", (event) => {
      const item = event.target.closest("[data-section]");
      if (!item || item.hidden) return;
      navigate(item.dataset.section);
    });
    window.addEventListener("hashchange", () => {
      if (!state.me) return;
      const section = location.hash.replace("#", "") || "dashboard";
      showSection(section);
    });
    $("#burger").addEventListener("click", () => $("#sidebar").classList.toggle("is-open"));

    $("#productsTable").addEventListener("click", (event) => {
      const edit = event.target.closest("[data-product-edit]");
      if (edit) { openProductEditor(edit.dataset.productEdit); return; }
      const remove = event.target.closest("[data-product-delete]");
      if (remove) deleteProduct(remove.dataset.productDelete);
    });
    $("#variantRows").addEventListener("input", (event) => {
      const row = event.target.closest("[data-variant-row]");
      if (row) updateVariantBadge(row);
    });
    $("#variantRows").addEventListener("click", (event) => {
      const remove = event.target.closest("[data-v-remove]");
      if (!remove) return;
      const rows = $$("[data-variant-row]");
      if (rows.length <= 1) { toast("Нужен хотя бы один вариант"); return; }
      remove.closest("[data-variant-row]").remove();
    });
    $("#categoriesTable").addEventListener("click", (event) => {
      const edit = event.target.closest("[data-category-edit]");
      if (edit) { openCategoryEditor(edit.dataset.categoryEdit); return; }
      const remove = event.target.closest("[data-category-delete]");
      if (remove) deleteCategory(remove.dataset.categoryDelete);
    });
    $("#ordersTable").addEventListener("click", async (event) => {
      const remove = event.target.closest("[data-order-delete]");
      if (remove) {
        event.stopPropagation();
        const order = state.orders.find((o) => String(o.id) === String(remove.dataset.orderDelete));
        if (!order) return;
        remove.disabled = true;
        const deleted = await deleteOrder(order);
        if (deleted) await Promise.all([loadOrders(), loadDashboard()]);
        else remove.disabled = false;
        return;
      }
      const open = event.target.closest("[data-order-open]");
      if (open) { openOrder(open.dataset.orderOpen); return; }
      const row = event.target.closest("tr[data-order]");
      if (row) openOrder(row.dataset.order);
    });
    $("#recentOrders").addEventListener("click", (event) => {
      const row = event.target.closest("[data-order]");
      if (row) openOrder(row.dataset.order);
    });
    const orderDelete = $("#orderDelete");
    if (orderDelete) {
      orderDelete.addEventListener("click", async () => {
        const order = state.currentOrder;
        if (!order) return;
        orderDelete.disabled = true;
        const original = orderDelete.textContent;
        orderDelete.textContent = "Удаляем…";
        const deleted = await deleteOrder(order);
        if (deleted) {
          closeDialog($("#orderDialog"));
          const detail = $("#orderDetail");
          if (detail) detail.innerHTML = "";
          orderDelete.hidden = true;
          if (state.section === "orders") await Promise.all([loadOrders(), loadDashboard()]);
          else if (state.section === "dashboard") loadDashboard();
        }
        orderDelete.disabled = false;
        orderDelete.textContent = original;
      });
    }
    $("#staffTable").addEventListener("click", (event) => {
      const edit = event.target.closest("[data-staff-edit]");
      if (edit) openStaffEditor(edit.dataset.staffEdit);
    });
    document.addEventListener("click", (event) => {
      const close = event.target.closest("[data-close]");
      if (close) {
        const dialog = close.closest("dialog");
        if (dialog) closeDialog(dialog);
      }
      const goto = event.target.closest("[data-goto]");
      if (goto) navigate(goto.dataset.goto);
    });
    $$("dialog.admin-dialog").forEach((dialog) => {
      dialog.addEventListener("click", (event) => {
        if (event.target === dialog) closeDialog(dialog);
      });
    });
  }

  async function boot() {
    bindEvents();
    try {
      state.me = await api("/api/v1/admin/me");
      showApp();
    } catch (error) {
      showLogin(error.status === 401 ? "" : error.message);
    }
  }

  boot();
})();

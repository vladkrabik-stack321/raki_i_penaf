/* Раки в Пене — storefront logic */
(() => {
  "use strict";

  const $ = (selector, root = document) => root.querySelector(selector);
  const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));

  const CART_KEY = "raki_cart_token_v1";

  const state = {
    settings: null,
    categories: [],
    categoryIndex: new Map(),
    products: [],
    activeRoot: "all",
    activeLeaf: null,
    search: "",
    cart: { token: loadToken(), items: [], total: 0, count: 0 },
    currentProduct: null,
    selectedVariantId: null,
    selectedPrep: "",
    qty: 1,
    toastTimer: null,
  };

  /* ---------- utilities ---------- */

  function escapeHtml(value) {
    return String(value == null ? "" : value).replace(/[&<>"']/g, (ch) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
    }[ch]));
  }

  function money(kopecks) {
    const rubles = Math.round((Number(kopecks) || 0) / 100);
    return `${new Intl.NumberFormat("ru-RU").format(rubles)} ₽`;
  }

  function plural(n, forms) {
    const mod10 = n % 10;
    const mod100 = n % 100;
    if (mod10 === 1 && mod100 !== 11) return forms[0];
    if (mod10 >= 2 && mod10 <= 4 && (mod100 < 10 || mod100 >= 20)) return forms[1];
    return forms[2];
  }

  function readStorage(key) {
    try { return localStorage.getItem(key); } catch { return null; }
  }
  function writeStorage(key, value) {
    try {
      if (value) localStorage.setItem(key, value);
      else localStorage.removeItem(key);
    } catch { /* private mode */ }
  }
  function loadToken() { return readStorage(CART_KEY) || ""; }

  async function api(path, options = {}) {
    const opts = { method: options.method || "GET", headers: { Accept: "application/json" }, cache: "no-store" };
    if (options.body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(options.body);
    }
    if (state.cart.token) opts.headers["X-Cart-Token"] = state.cart.token;
    const response = await fetch(path, opts);
    let data = null;
    try { data = await response.json(); } catch { /* non-JSON response */ }
    if (!response.ok) {
      throw new Error((data && data.error) || "Не удалось выполнить запрос. Попробуйте ещё раз.");
    }
    return data;
  }

  function toast(message) {
    const el = $("#toast");
    if (!el) return;
    el.textContent = message;
    el.hidden = false;
    requestAnimationFrame(() => el.classList.add("is-visible"));
    clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(() => {
      el.classList.remove("is-visible");
      setTimeout(() => { el.hidden = true; }, 260);
    }, 2800);
  }

  function syncScrollLock() {
    const dialogOpen = Boolean(document.querySelector("dialog.modal[open]"));
    const drawerOpen = $("#cartDrawer")?.classList.contains("is-open");
    document.body.classList.toggle("no-scroll", Boolean(dialogOpen || drawerOpen));
  }

  async function copyText(text, message) {
    try {
      await navigator.clipboard.writeText(text);
      toast(message);
    } catch {
      const area = document.createElement("textarea");
      area.value = text;
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.appendChild(area);
      area.select();
      try {
        document.execCommand("copy");
        toast(message);
      } catch {
        toast("Не удалось скопировать номер");
      }
      area.remove();
    }
  }

  /* ---------- site settings ---------- */

  function hoursRange(text) {
    const match = String(text || "").match(/(\d{1,2}:\d{2})\s*(?:[—–-]|до)\s*(\d{1,2}:\d{2})/i);
    return match ? `с ${match[1]} до ${match[2]}` : String(text || "");
  }

  function cityFromAddress(address) {
    const raw = String(address || "").trim();
    if (!raw) return "Тюмень";
    const first = raw.split(/[·,]/)[0].trim().replace(/^г\.?\s*/i, "");
    return first || "Тюмень";
  }

  function applySettings(settings) {
    if (!settings) return;
    state.settings = settings;
    const siteName = settings.site_name || "Раки в Пене";
    const phoneText = settings.phone || "+7 (903) 979-13-60";
    const emailText = settings.email || "info@rakipena.ru";
    const hoursText = settings.hours || "Ежедневно 10:00 — 23:00";

    document.title = `${siteName} — живые раки и морепродукты с доставкой`;
    const ogTitle = document.querySelector('meta[property="og:title"]');
    if (ogTitle) ogTitle.setAttribute("content", `${siteName} — раки и морепродукты`);
    const brand = $(".brand");
    if (brand) brand.setAttribute("aria-label", `${siteName} — на главную`);
    const brandLogo = brand ? brand.querySelector("img") : null;
    if (brandLogo) brandLogo.setAttribute("alt", siteName);
    const footerSiteName = $("#footerSiteName");
    if (footerSiteName) footerSiteName.textContent = siteName;

    $("#contactPhone").textContent = phoneText;
    $("#footerPhone").textContent = phoneText;
    const topPhone = $(".topbar-phone .phone-copy");
    if (topPhone) topPhone.textContent = phoneText;
    const headerPhone = $("#headerPhone strong");
    if (headerPhone) headerPhone.textContent = phoneText;
    const cartPhone = $("#cartPhone");
    if (cartPhone) cartPhone.textContent = phoneText;

    $("#contactEmail").textContent = emailText;
    $("#contactEmail").setAttribute("href", "mailto:" + emailText);
    $("#footerEmail").textContent = emailText;
    $("#footerEmail").setAttribute("href", "mailto:" + emailText);

    $("#contactHours").textContent = hoursText;
    $("#footerHours").textContent = hoursText;
    const topbarHours = $("#topbarHours");
    if (topbarHours) topbarHours.textContent = hoursText;
    const aboutHours = $("#aboutHours");
    if (aboutHours) aboutHours.textContent = hoursText;
    const cartCallNote = $("#cartCallNote");
    if (cartCallNote) cartCallNote.textContent = hoursText;
    const shortHours = hoursRange(hoursText);
    const heroHours = $("#heroHours");
    if (heroHours) heroHours.textContent = shortHours;
    const deliveryHoursInline = $("#deliveryHoursInline");
    if (deliveryHoursInline) deliveryHoursInline.textContent = shortHours;

    const city = cityFromAddress(settings.address);
    for (const selector of ["#topbarCity", "#heroCity", "#aboutCity", "#deliveryCity", "#footerCity"]) {
      const el = $(selector);
      if (el) el.textContent = city;
    }

    if (settings.address) {
      $("#contactAddress").textContent = settings.address;
      const footerAddress = $("#footerAddress");
      if (footerAddress) footerAddress.textContent = settings.address;
    }
    if (settings.delivery_note) $("#deliveryNote").textContent = settings.delivery_note;

    const vk = $("#contactVK");
    if (vk) {
      const url = String(settings.vk || "").trim();
      if (url) {
        vk.hidden = false;
        vk.setAttribute("href", url);
      } else {
        vk.hidden = true;
      }
    }
  }

  /* ---------- catalog ---------- */

  function indexCategories(tree) {
    state.categories = tree || [];
    state.categoryIndex = new Map();
    const walk = (list, root) => {
      for (const category of list) {
        const hasChildren = Array.isArray(category.children) && category.children.length > 0;
        const rootSlug = root ? root.slug : category.slug;
        state.categoryIndex.set(category.slug, { ...category, rootSlug });
        if (hasChildren) walk(category.children, category);
      }
    };
    walk(state.categories, null);
  }

  function rootCategories() {
    return state.categories.filter((c) => !c.parent_id);
  }

  function renderTabs() {
    const rootTabs = $("#rootTabs");
    const roots = rootCategories();
    const tabs = [{ slug: "all", name: "Всё меню" }, ...roots];
    rootTabs.innerHTML = tabs.map((root) => `
      <button class="tab${state.activeRoot === root.slug ? " is-active" : ""}" type="button"
        role="tab" aria-selected="${state.activeRoot === root.slug}" data-root="${escapeHtml(root.slug)}">
        ${escapeHtml(root.name)}
      </button>`).join("");

    const leafTabs = $("#leafTabs");
    const activeRoot = roots.find((c) => c.slug === state.activeRoot);
    if (!activeRoot || !activeRoot.children || state.activeRoot === "all") {
      leafTabs.innerHTML = "";
      return;
    }
    leafTabs.innerHTML = [
      `<button class="tab${state.activeLeaf === null ? " is-active" : ""}" type="button" role="tab"
        aria-selected="${state.activeLeaf === null}" data-leaf="">Все разделы</button>`,
      ...activeRoot.children.map((child) => `
        <button class="tab${state.activeLeaf === child.slug ? " is-active" : ""}" type="button" role="tab"
          aria-selected="${state.activeLeaf === child.slug}" data-leaf="${escapeHtml(child.slug)}">
          ${escapeHtml(child.name)}
        </button>`),
    ].join("");
  }

  function renderFeatured() {
    const grid = $("#featuredGrid");
    const featured = state.products.filter((p) => p.featured).slice(0, 4);
    if (!featured.length) featured.push(...state.products.slice(0, 3));
    grid.innerHTML = featured.map((product) => {
      const media = product.image_url
        ? `<img src="${escapeHtml(product.image_url)}" alt="${escapeHtml(product.name)}" loading="lazy" width="800" height="500">`
        : `<div class="featured-placeholder"><img src="/img/logo-icon-light.svg" alt="" width="58" height="59"></div>`;
      return `
        <article class="featured-card">
          <div class="featured-media">
            ${media}
            ${product.badge ? `<span class="featured-badge">${escapeHtml(product.badge)}</span>` : ""}
          </div>
          <div class="featured-body">
            <p class="featured-cat">${escapeHtml(product.category || "Меню")}</p>
            <h3 class="featured-name"><button type="button" data-product="${product.id}">${escapeHtml(product.name)}</button></h3>
            <p class="featured-desc">${escapeHtml(product.description || "")}</p>
            <div class="featured-foot">
              <div class="featured-price">${escapeHtml(product.price_display || money(product.price_min))}<small>${product.variants.length > 1 ? "цена от" : "за порцию"}</small></div>
              <button class="featured-add" type="button" data-quick-add="${product.id}" aria-label="Добавить «${escapeHtml(product.name)}» в корзину">+</button>
            </div>
          </div>
        </article>`;
    }).join("");
  }

  function availableVariants(product) {
    return (product.variants || []).filter((variant) => variant.available !== false);
  }

  function hasOptions(product) {
    return (product.variants || []).length > 1 || (product.preparation_options || []).length > 0;
  }

  function weightLabel(product) {
    const variants = availableVariants(product);
    if (!variants.length) return "Нет в наличии";
    if (variants.length === 1) return variants[0].weight || variants[0].name;
    return `${variants.length} ${plural(variants.length, ["вариант", "варианта", "вариантов"])}`;
  }

  function renderMenu() {
    const container = $("#menuGroups");
    if (!state.products.length) {
      container.innerHTML = `<div class="menu-empty">Меню временно недоступно.</div>`;
      return;
    }
    const query = state.search.trim().toLowerCase();
    let products = state.products;

    if (query) {
      products = products.filter((product) => {
        const haystack = [product.name, product.description, product.category, product.group].join(" ").toLowerCase();
        return haystack.includes(query);
      });
    } else if (state.activeLeaf) {
      products = products.filter((product) => product.category_slug === state.activeLeaf);
    } else if (state.activeRoot !== "all") {
      products = products.filter((product) => product.group_slug === state.activeRoot);
    }

    if (!products.length) {
      container.innerHTML = `<div class="menu-empty">
        <p>Ничего не нашлось${query ? ` по запросу «${escapeHtml(state.search.trim())}»` : ""}.</p>
      </div>`;
      return;
    }

    const groups = new Map();
    for (const product of products) {
      const key = product.category_slug || "other";
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(product);
    }

    const note = query
      ? `<p class="menu-search-note">Найдено ${products.length} ${plural(products.length, ["позиция", "позиции", "позиций"])} по запросу «${escapeHtml(state.search.trim())}»</p>`
      : "";

    const sections = Array.from(groups.entries()).map(([slug, items]) => {
      const category = state.categoryIndex.get(slug) || { name: items[0].category, description: "" };
      return `
        <section class="menu-group" aria-label="${escapeHtml(category.name)}">
          <div class="menu-group-head">
            <div>
              <h3>${escapeHtml(category.name)}</h3>
              ${category.description ? `<p>${escapeHtml(category.description)}</p>` : ""}
            </div>
            <span class="menu-group-count">${items.length} ${plural(items.length, ["позиция", "позиции", "позиций"])}</span>
          </div>
          <div class="dish-grid">
            ${items.map(dishHTML).join("")}
          </div>
        </section>`;
    }).join("");

    container.innerHTML = note + sections;
  }

  function dishHTML(product) {
    const variants = availableVariants(product);
    const canBuy = variants.length > 0;
    return `
      <article class="dish">
        <div class="dish-main">
          <div class="dish-name"><button type="button" data-product="${product.id}">${escapeHtml(product.name)}</button></div>
          ${product.description ? `<p class="dish-desc">${escapeHtml(product.description)}</p>` : ""}
          <p class="dish-weight">${escapeHtml(weightLabel(product))}</p>
        </div>
        <div class="dish-side">
          <div class="dish-price">${escapeHtml(product.price_display || money(product.price_min))}</div>
          <button class="dish-add" type="button" data-quick-add="${product.id}"
            ${canBuy ? "" : "disabled"} aria-label="Добавить «${escapeHtml(product.name)}» в корзину">+</button>
        </div>
      </article>`;
  }

  async function loadCatalog() {
    $("#menuGroups").innerHTML = `<div class="menu-loading"><span class="spinner"></span> Загружаем меню…</div>`;
    try {
      const [categories, products] = await Promise.all([
        api("/api/v1/categories"),
        api("/api/v1/products"),
      ]);
      indexCategories(categories);
      state.products = products || [];
      renderTabs();
      renderFeatured();
      renderMenu();
    } catch (error) {
      $("#featuredGrid").innerHTML = "";
      $("#menuGroups").innerHTML = `<div class="menu-empty">
        <p>${escapeHtml(error.message)}</p>
        <p><button class="btn btn-ghost" type="button" data-retry-menu>Попробовать снова</button></p>
      </div>`;
    }
  }

  /* ---------- cart ---------- */

  function setCart(cart) {
    if (!cart) return;
    if (cart.token) state.cart.token = cart.token;
    state.cart.items = Array.isArray(cart.items) ? cart.items : [];
    state.cart.total = Number(cart.total) || 0;
    state.cart.count = Number(cart.count) || 0;
    writeStorage(CART_KEY, state.cart.token);
    renderCart();
  }

  function emptyCartHTML() {
    return `<div class="cart-empty">
      <img src="/img/logo-icon-red.svg" alt="" width="52" height="53" aria-hidden="true">
      <p>Пока пусто. Добавьте раков или морепродукты из меню — сумму посчитаем сразу.</p>
      <button class="btn btn-primary" type="button" data-cart-action="menu">В меню</button>
    </div>`;
  }

  function renderCart() {
    const items = state.cart.items || [];
    const count = state.cart.count || 0;
    const cartCount = $("#cartCount");
    cartCount.textContent = String(count);
    cartCount.hidden = count === 0;

    const fabCount = $("#cartFabCount");
    fabCount.textContent = String(count);
    fabCount.hidden = count === 0;
    $("#cartFabTotal").textContent = count > 0 ? money(state.cart.total) : "Корзина";

    const body = $("#cartBody");
    const foot = $("#cartFoot");
    const summary = $("#cartSummary");
    if (!items.length) {
      body.innerHTML = emptyCartHTML();
      summary.hidden = true;
      foot.classList.add("is-empty");
      foot.hidden = false;
      return;
    }

    body.innerHTML = items.map((item) => {
      const meta = [item.variant_name, item.preparation].filter(Boolean);
      const thumb = item.image_url
        ? `<img src="${escapeHtml(item.image_url)}" alt="" loading="lazy">`
        : `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 7h12l1.2 12.2a1.5 1.5 0 0 1-1.5 1.8H6.3a1.5 1.5 0 0 1-1.5-1.8L6 7Z" fill="none" stroke="currentColor" stroke-width="1.6"/><path d="M9 7V5.8A3 3 0 0 1 12 3a3 3 0 0 1 3 2.8V7" fill="none" stroke="currentColor" stroke-width="1.6"/></svg>`;
      return `
        <div class="cart-item${item.available === false ? " is-unavailable" : ""}">
          <div class="cart-thumb">${thumb}</div>
          <div class="cart-item-main">
            <p class="cart-item-name">${escapeHtml(item.product_name)}</p>
            ${meta.length ? `<p class="cart-item-meta">${meta.map((part) => `<span>${escapeHtml(part)}</span>`).join("")}</p>` : ""}
            ${item.available === false ? `<p class="cart-unavailable">Недоступно — удалите позицию</p>` : ""}
            <div class="cart-item-bottom">
              <div class="mini-qty">
                <button type="button" data-cart-action="dec" data-id="${item.id}" aria-label="Уменьшить количество">−</button>
                <span>${item.quantity}</span>
                <button type="button" data-cart-action="inc" data-id="${item.id}" aria-label="Увеличить количество">+</button>
              </div>
              <span class="cart-item-price">${money(item.total)}</span>
            </div>
          </div>
          <button class="cart-remove" type="button" data-cart-action="remove" data-id="${item.id}" aria-label="Удалить позицию">×</button>
        </div>`;
    }).join("");

    summary.hidden = false;
    foot.classList.remove("is-empty");
    foot.hidden = false;
    $("#cartTotal").textContent = money(state.cart.total);
  }

  function findCartItem(id) {
    return state.cart.items.find((item) => String(item.id) === String(id));
  }

  async function mutateCart(path, method, body) {
    try {
      const cart = await api(path, { method, body });
      setCart(cart);
    } catch (error) {
      toast(error.message);
    }
  }

  async function addToCart(variantId, quantity, preparation, openDrawer = false) {
    try {
      const cart = await api("/api/v1/cart/items", {
        method: "POST",
        body: { variant_id: variantId, quantity, preparation: preparation || "" },
      });
      setCart(cart);
      if (openDrawer) openCart();
      else toast("Добавлено в корзину");
    } catch (error) {
      toast(error.message);
    }
  }

  function quickAdd(productId) {
    const product = state.products.find((p) => String(p.id) === String(productId));
    if (!product) return;
    if (hasOptions(product)) {
      openProduct(product.id);
      return;
    }
    const variant = availableVariants(product)[0];
    if (!variant) { toast("Этой позиции сейчас нет в наличии"); return; }
    addToCart(variant.id, 1, "");
  }

  function openCart() {
    if (!$("#cartDrawer")) return;
    $("#cartOverlay").hidden = false;
    document.body.classList.add("no-scroll");
    requestAnimationFrame(() => {
      $("#cartOverlay").classList.add("is-open");
      $("#cartDrawer").classList.add("is-open");
      $("#cartDrawer").setAttribute("aria-hidden", "false");
    });
    setTimeout(() => $("#cartClose").focus(), 50);
  }

  function closeCart(restoreFocus = true) {
    const drawer = $("#cartDrawer");
    const overlay = $("#cartOverlay");
    drawer.classList.remove("is-open");
    overlay.classList.remove("is-open");
    drawer.setAttribute("aria-hidden", "true");
    document.body.classList.remove("no-scroll");
    setTimeout(() => {
      if (!drawer.classList.contains("is-open")) overlay.hidden = true;
    }, 300);
    if (restoreFocus) $("#cartOpen").focus();
  }

  /* ---------- product modal ---------- */

  function openProduct(productId) {
    const product = state.products.find((p) => String(p.id) === String(productId));
    if (!product) return;
    state.currentProduct = product;
    state.qty = 1;

    const media = $("#productModalMedia");
    const image = $("#productModalImage");
    if (product.image_url) {
      media.classList.remove("placeholder");
      image.hidden = false;
      image.src = product.image_url;
      image.alt = product.name;
    } else {
      media.classList.add("placeholder");
      image.hidden = true;
      image.removeAttribute("src");
      image.alt = "";
    }

    $("#productModalCategory").textContent = product.category || "Меню";
    $("#productModalTitle").textContent = product.name;
    $("#productModalDesc").textContent = product.description || "";

    const variants = product.variants || [];
    const sellable = availableVariants(product);
    state.selectedVariantId = sellable[0]?.id ?? variants[0]?.id ?? null;

    $("#variantList").innerHTML = variants.map((variant) => `
      <label class="variant-option">
        <input type="radio" name="variantChoice" value="${variant.id}"
          ${variant.id === state.selectedVariantId ? "checked" : ""} ${variant.available === false ? "disabled" : ""}>
        <span><strong>${escapeHtml(variant.name)}</strong><small>${money(variant.price)}</small></span>
      </label>`).join("");

    const preparations = product.preparation_options || [];
    state.selectedPrep = preparations[0] || "";
    const prepBlock = $("#prepBlock");
    if (preparations.length) {
      prepBlock.hidden = false;
      $("#prepList").innerHTML = preparations.map((prep) => `
        <label class="prep-option">
          <input type="radio" name="prepChoice" value="${escapeHtml(prep)}" ${prep === state.selectedPrep ? "checked" : ""}>
          <span>${escapeHtml(prep)}</span>
        </label>`).join("");
    } else {
      prepBlock.hidden = true;
      $("#prepList").innerHTML = "";
    }

    $("#qtyValue").textContent = "1";
    updateModalPrice();
    const dialog = $("#productModal");
    if (!dialog.open) dialog.showModal();
    syncScrollLock();
  }

  function updateModalPrice() {
    const product = state.currentProduct;
    if (!product) return;
    const variant = (product.variants || []).find((v) => v.id === state.selectedVariantId) || availableVariants(product)[0];
    const unit = variant ? variant.price : product.price_min;
    $("#modalPrice").textContent = money(unit * state.qty);
    $("#qtyValue").textContent = String(state.qty);
    $("#addToCart").disabled = !variant || variant.available === false;
  }

  /* ---------- events ---------- */

  function bindEvents() {
    $("#year").textContent = String(new Date().getFullYear());

    window.addEventListener("scroll", () => {
      $(".site-header").classList.toggle("is-scrolled", window.scrollY > 8);
    }, { passive: true });

    $("#menuToggle").addEventListener("click", () => {
      const nav = $("#mainNav");
      const open = nav.classList.toggle("is-open");
      $("#menuToggle").setAttribute("aria-expanded", String(open));
    });
    $$("#mainNav a").forEach((link) => link.addEventListener("click", () => {
      $("#mainNav").classList.remove("is-open");
      $("#menuToggle").setAttribute("aria-expanded", "false");
    }));

    $("#rootTabs").addEventListener("click", (event) => {
      const button = event.target.closest("[data-root]");
      if (!button) return;
      state.activeRoot = button.dataset.root;
      state.activeLeaf = null;
      state.search = "";
      $("#menuSearch").value = "";
      renderTabs();
      renderMenu();
    });

    $("#leafTabs").addEventListener("click", (event) => {
      const button = event.target.closest("[data-leaf]");
      if (!button) return;
      state.activeLeaf = button.dataset.leaf || null;
      renderTabs();
      renderMenu();
    });

    let searchTimer = null;
    $("#menuSearch").addEventListener("input", (event) => {
      clearTimeout(searchTimer);
      const value = event.currentTarget.value;
      searchTimer = setTimeout(() => {
        state.search = value;
        renderMenu();
      }, 120);
    });

    $("#featuredGrid").addEventListener("click", handleProductClick);
    $("#menuGroups").addEventListener("click", handleProductClick);

    function handleProductClick(event) {
      const productButton = event.target.closest("[data-product]");
      if (productButton) { openProduct(productButton.dataset.product); return; }
      const addButton = event.target.closest("[data-quick-add]");
      if (addButton) { quickAdd(addButton.dataset.quickAdd); return; }
      if (event.target.closest("[data-retry-menu]")) loadCatalog();
    }

    $("#variantList").addEventListener("change", (event) => {
      if (event.target.name !== "variantChoice") return;
      state.selectedVariantId = Number(event.target.value);
      updateModalPrice();
    });
    $("#prepList").addEventListener("change", (event) => {
      if (event.target.name !== "prepChoice") return;
      state.selectedPrep = event.target.value;
    });
    $("#qtyMinus").addEventListener("click", () => {
      state.qty = Math.max(1, state.qty - 1);
      updateModalPrice();
    });
    $("#qtyPlus").addEventListener("click", () => {
      state.qty = Math.min(99, state.qty + 1);
      updateModalPrice();
    });
    $("#addToCart").addEventListener("click", async () => {
      if (!state.currentProduct || !state.selectedVariantId) return;
      const variant = (state.currentProduct.variants || []).find((v) => v.id === state.selectedVariantId);
      if (!variant || variant.available === false) { toast("Этот вариант недоступен"); return; }
      $("#productModal").close();
      await addToCart(variant.id, state.qty, state.selectedPrep, true);
    });

    $("#cartOpen").addEventListener("click", openCart);
    $("#cartFab").addEventListener("click", openCart);
    $("#cartClose").addEventListener("click", () => closeCart());
    $("#cartOverlay").addEventListener("click", () => closeCart());

    $("#cartBody").addEventListener("click", (event) => {
      const button = event.target.closest("[data-cart-action]");
      if (!button) return;
      const action = button.dataset.cartAction;
      if (action === "menu") { closeCart(); return; }
      const item = findCartItem(button.dataset.id);
      if (!item) return;
      if (action === "inc") {
        mutateCart(`/api/v1/cart/items/${item.id}`, "PATCH", { quantity: Math.min(99, item.quantity + 1) });
      } else if (action === "dec") {
        mutateCart(`/api/v1/cart/items/${item.id}`, "PATCH", { quantity: Math.max(0, item.quantity - 1) });
      } else if (action === "remove") {
        mutateCart(`/api/v1/cart/items/${item.id}`, "DELETE");
      }
    });

    document.addEventListener("click", (event) => {
      const openCartButton = event.target.closest("[data-open-cart]");
      if (openCartButton) { openCart(); return; }

      const copyPhoneButton = event.target.closest("[data-copy-phone]");
      if (copyPhoneButton) {
        copyText(state.settings?.phone || "+7 (903) 979-13-60", "Телефон скопирован");
        return;
      }

      const closeButton = event.target.closest("[data-close]");
      if (closeButton) {
        const dialog = closeButton.closest("dialog");
        if (dialog) dialog.close();
      }
    });

    $$("dialog.modal").forEach((dialog) => {
      dialog.addEventListener("close", syncScrollLock);
      dialog.addEventListener("click", (event) => {
        if (event.target === dialog) dialog.close();
      });
    });

    document.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && $("#cartDrawer").classList.contains("is-open")) {
        closeCart();
      }
    });
  }

  async function loadCart() {
    try {
      const cart = await api("/api/v1/cart");
      setCart(cart);
    } catch {
      setCart({ items: [], total: 0, count: 0 });
    }
  }

  async function init() {
    bindEvents();
    loadCart();
    try {
      const settings = await api("/api/v1/site");
      applySettings(settings);
    } catch { /* keep static contacts */ }
    await loadCatalog();
  }

  init();
})();

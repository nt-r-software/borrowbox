const $ = (selector, root = document) => root.querySelector(selector);

const fieldErrors = {
  required: "Este campo es obligatorio.",
  too_long: "El texto es demasiado largo.",
  invalid_date: "Introduce una fecha válida.",
  in_past: "La fecha no puede ser anterior a hoy.",
  not_found: "Este objeto ya no existe.",
};
const requestErrors = {
  item_on_loan: "Este objeto ya está prestado.",
  already_returned: "Este préstamo ya estaba devuelto.",
};
const genericError = "No se ha podido completar la operación. Inténtalo de nuevo.";

// --- API -------------------------------------------------------------------

class ApiError extends Error {
  constructor({ code, fields } = {}) {
    super(requestErrors[code] ?? genericError);
    this.fields = fields ?? {};
  }
}

async function api(path, body) {
  const options = body && {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  };
  let response, data;
  try {
    response = await fetch(`/api/${path}`, options);
    data = await response.json();
  } catch {
    throw new ApiError();
  }
  if (!response.ok) throw new ApiError(data.error);
  return data;
}

// --- Formatting ------------------------------------------------------------

// Dates travel as YYYY-MM-DD. Reading and printing them in UTC keeps the day
// stable whatever the browser's time zone is.
const format = (options) => {
  const formatter = new Intl.DateTimeFormat("es", { ...options, timeZone: "UTC" });
  return (date) => formatter.format(new Date(date));
};
const day = format({ day: "numeric" });
const month = format({ month: "short" });
const fullDate = format({ day: "numeric", month: "short", year: "numeric" });

const count = (n, one, many) => `${n} ${n === 1 ? one : many}`;

function dueText({ days_until_due: days }) {
  if (days === 0) return "Vence hoy";
  if (days === 1) return "Vence mañana";
  if (days > 1) return `Vence en ${days} días`;
  return `Venció hace ${count(-days, "día", "días")}`;
}

// --- Rendering -------------------------------------------------------------

// User text only reaches the page through textContent/append, never as HTML.
function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

const dateBlock = (date) =>
  el("div", { className: "date", title: fullDate(date) },
    el("b", { textContent: day(date) }), el("span", { textContent: month(date) }));

const button = (text, label, onclick) => {
  const node = el("button", { type: "button", className: "quiet", textContent: text, onclick });
  node.setAttribute("aria-label", label);
  return node;
};

const returnButton = (loan) =>
  button("Devuelto", `Marcar ${loan.item_name} como devuelto`, () => openReturn(loan));

function loanCard(loan) {
  return el("li", { className: loan.overdue ? "dated late" : "dated" },
    dateBlock(loan.due_on),
    el("div", {},
      el("p", { className: "name", textContent: loan.item_name }),
      el("p", { className: "detail", textContent: loan.borrower }),
      el("p", { className: "detail when", textContent: dueText(loan) })),
    returnButton(loan));
}

function itemRow(item) {
  const loan = item.active_loan;
  return el("li", { className: loan?.overdue ? "late" : "" },
    el("div", {},
      el("p", { className: "name", textContent: item.name }),
      ...(item.description ? [el("p", { className: "detail", textContent: item.description })] : []),
      el("p", { className: "detail" }, ...(loan
        ? [`Lo tiene ${loan.borrower} · `, el("span", { className: "when", textContent: dueText(loan) })]
        : ["Disponible"]))),
    loan ? returnButton(loan) : button("Prestar", `Prestar ${item.name}`, () => openLoan(item.id)));
}

function returnedRow(loan) {
  return el("li", {},
    el("div", {},
      el("p", { className: "name", textContent: loan.item_name }),
      el("p", { className: "detail", textContent: `${loan.borrower} · Devuelto el ${fullDate(loan.returned_on)}` })));
}

const list = (rows, empty) => el("ul", { className: "list" },
  ...(rows.length ? rows : [el("li", { className: "empty", textContent: empty })]));

const column = (title, hint, total, rows, empty, ...footer) =>
  el("section", {},
    el("h3", {}, title, el("span", { textContent: total })),
    el("p", { className: "detail", textContent: hint }),
    list(rows, empty), ...footer);

const recentReturns = 4;

const views = {
  "#panel": {
    path: "loans",
    summary(loans) {
      const pending = loans.filter((loan) => !loan.returned_on);
      if (!pending.length) return "No tienes nada prestado";
      const late = pending.filter((loan) => loan.overdue).length;
      return count(pending.length, "objeto fuera de casa", "objetos fuera de casa") +
        (late ? `, ${count(late, "vencido", "vencidos")}` : "");
    },
    // The API already sorts loans: urgent ones first, then recent returns.
    content(loans) {
      const pending = loans.filter((loan) => !loan.returned_on);
      const lent = pending.filter((loan) => loan.days_until_due > 0);
      const due = pending.filter((loan) => loan.days_until_due <= 0);
      const returned = loans.filter((loan) => loan.returned_on);
      return el("div", { className: "board" },
        column("Prestados", "Todavía dentro de plazo", lent.length, lent.map(loanCard),
          "Ningún préstamo dentro de plazo."),
        column("Pendientes de devolución", "El plazo termina hoy o ya ha pasado", due.length, due.map(loanCard),
          "Nada que reclamar por ahora."),
        column("Devueltos", "Las devoluciones más recientes", returned.length,
          returned.slice(0, recentReturns).map(returnedRow), "Aún no hay devoluciones.",
          ...(returned.length > recentReturns
            ? [el("a", { href: "#historial", textContent: "Ver todo el historial" })] : [])));
    },
  },
  "#objetos": {
    path: "items",
    summary: (items) => items.length ? count(items.length, "objeto", "objetos") : "Aún no hay objetos",
    content: (items) => list(items.map(itemRow), "Añade el primer objeto que quieras prestar."),
  },
  "#historial": {
    path: "loans?status=returned",
    summary: (loans) => loans.length
      ? count(loans.length, "préstamo devuelto", "préstamos devueltos") : "Aún no hay devoluciones",
    content: (loans) => list(loans.map(returnedRow), "Los préstamos devueltos quedarán registrados aquí."),
  },
};

let latestRender = 0;

async function render() {
  const hash = location.hash in views ? location.hash : "#panel";
  const view = views[hash];
  for (const link of document.querySelectorAll("nav a")) {
    if (link.hash === hash) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }

  const current = ++latestRender;
  let content, summary;
  try {
    const data = await api(view.path);
    summary = view.summary(data);
    content = view.content(data);
  } catch (error) {
    if (!(error instanceof ApiError)) throw error;
    summary = "No se han podido cargar los datos";
    content = list([], "Comprueba que el servidor está en marcha y recarga la página.");
  }
  if (current !== latestRender) return; // the user already moved to another view
  $("#summary").textContent = summary;
  $("#content").replaceChildren(content);
}

let toastTimer;
function toast(message) {
  $("#toast").textContent = message;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { $("#toast").textContent = ""; }, 4000);
}

// --- Dialogs ---------------------------------------------------------------

function showErrors(form, fields = {}, formMessage = "") {
  for (const node of form.querySelectorAll("[data-error]")) {
    const name = node.dataset.error;
    const code = fields[name];
    node.textContent = name === "form" ? formMessage : code ? fieldErrors[code] ?? genericError : "";
    form.elements[name]?.setAttribute("aria-invalid", Boolean(code));
  }
  $("[aria-invalid=true]", form)?.focus();
}

// Wires a dialog so that submitting it runs `submit`, which returns the
// confirmation message. The server is the only source of validation rules.
function setupDialog(id, submit) {
  const dialog = $(id);
  const form = $("form", dialog);
  const submitButton = $("button.primary", form);
  $("[data-close]", dialog).onclick = () => dialog.close();
  form.onsubmit = async (event) => {
    event.preventDefault();
    submitButton.disabled = true;
    showErrors(form);
    try {
      const message = await submit(Object.fromEntries(new FormData(form)));
      dialog.close();
      toast(message);
      await render();
      // The button that opened the dialog may be gone after rendering.
      if (document.activeElement === document.body) $("#summary").focus();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const hasFields = Object.keys(error.fields).length > 0;
      showErrors(form, error.fields, hasFields ? "" : error.message);
    } finally {
      submitButton.disabled = false;
    }
  };
  return () => {
    form.reset();
    showErrors(form);
    dialog.showModal();
  };
}

const showItemDialog = setupDialog("#item-dialog", async (data) => {
  const item = await api("items", data);
  return `${item.name} añadido`;
});

const showLoanDialog = setupDialog("#loan-dialog", async (data) => {
  const loan = await api("loans", { ...data, item_id: Number(data.item_id) });
  return `${loan.item_name} prestado a ${loan.borrower}`;
});

let returning;
const showReturnDialog = setupDialog("#return-dialog", async () => {
  const loan = await api(`loans/${returning.id}/return`, {});
  return `${loan.item_name} devuelto`;
});

function openReturn(loan) {
  returning = loan;
  $("#return-text").textContent = `${loan.item_name}, prestado a ${loan.borrower}.`;
  showReturnDialog();
}

async function openLoan(itemId) {
  let items;
  try {
    items = await api("items");
  } catch (error) {
    toast(error.message);
    return;
  }
  const available = items.filter((item) => !item.active_loan);
  if (!available.length) {
    toast(items.length ? "Todos los objetos están prestados" : "Añade primero un objeto");
    return;
  }
  $("#loan-item").replaceChildren(
    el("option", { value: "", textContent: "Elige un objeto" }),
    ...available.map((item) => el("option", { value: item.id, textContent: item.name })));
  showLoanDialog();
  if (itemId) {
    $("#loan-item").value = itemId;
    $("#loan-borrower").focus();
  }
}

$("#new-item").onclick = showItemDialog;
$("#new-loan").onclick = () => openLoan();
addEventListener("hashchange", render);
render();

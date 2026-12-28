// Steps through traces.json. A Go test checks that every snippet in that file
// still exists in the source file it names.
const $ = (selector) => document.querySelector(selector);

const response = await fetch("/traces.json");
const traces = await response.json();
let trace = traces[0];
let index = 0;

// Snippets keep the indentation of their source file; drop the common part.
function dedent(code) {
  const lines = code.split("\n");
  const indent = Math.min(...lines.map((line) => line.match(/^\s*/)[0].length));
  return lines.map((line) => line.slice(indent)).join("\n");
}

const choices = traces.map((candidate) => {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "quiet";
  button.textContent = candidate.name;
  button.onclick = () => { trace = candidate; index = 0; show(); };
  return button;
});
$(".choices").append(...choices);

function show() {
  const step = trace.steps[index];
  choices.forEach((button, i) => button.setAttribute("aria-pressed", traces[i] === trace));
  for (const layer of document.querySelectorAll("[data-layer]")) {
    if (layer.dataset.layer === step.layer) layer.setAttribute("aria-current", "step");
    else layer.removeAttribute("aria-current");
  }
  $("#step-title").textContent = step.title;
  $("#step-text").textContent = step.text;
  $("#step-file").textContent = step.file;
  $("#step-code").textContent = dedent(step.code);
  $("#position").textContent = `Paso ${index + 1} de ${trace.steps.length}`;
  $("#previous").disabled = index === 0;
  $("#next").disabled = index === trace.steps.length - 1;
}

$("#previous").onclick = () => { index--; show(); };
$("#next").onclick = () => { index++; show(); };
show();

import { $, api, busy, fieldError, toast } from "./app.js";

const emailForm = $("#email-form"), email = $("#email"), emailError = $("#email-error");
const codeForm = $("#code-form"), code = $("#code"), codeError = $("#code-error"), resend = $("#resend");
let challenge = "", cooldown;

async function send() {
  const { data } = await api("POST", "/api/auth/email", { email: email.value });
  challenge = data.challenge_id;
  $("#sent-to").textContent = data.email;
  $("#dev-note").hidden = !data.dev_mode;
  emailForm.hidden = true;
  codeForm.hidden = false;
  code.value = "";
  fieldError(code, codeError);
  code.focus();

  let left = 30;
  clearInterval(cooldown);
  const tick = () => {
    resend.disabled = left > 0;
    resend.textContent = left > 0 ? `Send a new code in ${left}s` : "Send a new code";
    if (left-- <= 0) clearInterval(cooldown);
  };
  tick();
  cooldown = setInterval(tick, 1000);
}

emailForm.addEventListener("submit", (e) => {
  e.preventDefault();
  fieldError(email, emailError);
  busy($("button", emailForm), () => send().catch((err) => fieldError(email, emailError, err.message)));
});

codeForm.addEventListener("submit", (e) => {
  e.preventDefault();
  fieldError(code, codeError);
  busy($("[type=submit]", codeForm), async () => {
    try {
      await api("POST", "/api/auth/verify", { challenge_id: challenge, code: code.value });
      location.replace("/dashboard");
    } catch (err) {
      fieldError(code, codeError, err.message);
      code.select();
    }
  });
});

// Submit as soon as the sixth digit is in, typed or pasted.
code.addEventListener("input", () => {
  code.value = code.value.replace(/\D/g, "");
  fieldError(code, codeError);
  if (code.value.length === 6) codeForm.requestSubmit();
});
code.addEventListener("paste", (e) => {
  e.preventDefault(); // maxlength would cut "123 456" short
  code.value = e.clipboardData.getData("text").replace(/\D/g, "").slice(0, 6);
  code.dispatchEvent(new Event("input"));
});

resend.addEventListener("click", () =>
  send().then(() => toast("New code sent")).catch((err) => fieldError(code, codeError, err.message)));
$("#change").addEventListener("click", () => {
  codeForm.hidden = true;
  emailForm.hidden = false;
  email.focus();
});
email.focus();

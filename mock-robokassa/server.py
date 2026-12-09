#!/usr/bin/env python3
"""Мок Robokassa для разработки: платёжная страница + уведомления ResultURL/SuccessURL/FailURL.

Только стандартная библиотека. Конфигурация: JSON-файл (MOCK_CONFIG, по умолчанию config.json).

Что имитируется:
  GET|POST /Merchant/Index.aspx       приём платежа, проверка подписи Пароля #1, страница оплаты
  POST     /mock/pay/{InvId}          «пользователь оплатил»: ResultURL (подпись Пароля #2) + редирект на SuccessURL
  POST     /mock/cancel/{InvId}       «пользователь отказался»: редирект на FailURL
  GET      /mock/payments[/{InvId}]   состояние платежей (JSON)
  GET      /healthz
"""
import hashlib
import html
import json
import logging
import os
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

log = logging.getLogger("mock-robokassa")

ALGOS = {"md5": hashlib.md5, "sha1": hashlib.sha1, "sha256": hashlib.sha256,
         "sha384": hashlib.sha384, "sha512": hashlib.sha512}
RETRY_DELAYS = (0.5, 1.0, 2.0)          # паузы между повторами ResultURL, как у настоящей Robokassa (но короче)
LOCK = threading.Lock()
PAYMENTS: dict[tuple[str, int], dict] = {}   # (login, InvId) -> платёж
CONFIG: dict = {}


# ---------------------------------------------------------------- подпись
def shp_params(params: dict) -> list[tuple[str, str]]:
    """Пользовательские параметры Shp_*: в подпись идут в алфавитном порядке."""
    items = [(k, v) for k, v in params.items() if k.lower().startswith("shp_")]
    return sorted(items, key=lambda kv: (kv[0].lower(), kv[0]))


def sign(algo: str, parts: list[str], shp: list[tuple[str, str]]) -> str:
    base = ":".join(parts + [f"{k}={v}" for k, v in shp])
    return ALGOS[algo](base.encode("utf-8")).hexdigest()


def fmt_sum(raw: str) -> str:
    """Как Robokassa шлёт сумму в ResultURL: шесть знаков после точки."""
    return f"{float(raw):.6f}"


# ---------------------------------------------------------------- сервер
def passwords(shop: dict, test: bool) -> tuple[str, str]:
    if test:
        return shop["test_password1"], shop["test_password2"]
    return shop["password1"], shop["password2"]


def http_call(method: str, url: str, params: dict) -> tuple[int, str]:
    data = urllib.parse.urlencode(params)
    if method == "GET":
        sep = "&" if "?" in url else "?"
        req = urllib.request.Request(f"{url}{sep}{data}", method="GET")
    else:
        req = urllib.request.Request(url, data=data.encode(), method="POST",
                                     headers={"Content-Type": "application/x-www-form-urlencoded"})
    try:
        with urllib.request.urlopen(req, timeout=5) as r:
            return r.status, r.read().decode("utf-8", "replace").strip()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace").strip()
    except Exception as e:  # noqa: BLE001  (сеть, DNS, таймаут)
        return 0, str(e)


def result_params(pay: dict, *, amount: str | None, bad_signature: bool) -> dict:
    shop = CONFIG["shops"][pay["login"]]
    _, pass2 = passwords(shop, pay["test"])
    out_sum = fmt_sum(amount or pay["out_sum"])
    sig = sign(shop.get("algo", "md5"), [out_sum, str(pay["inv_id"]), pass2], shp_params(pay["shp"]))
    if bad_signature:
        sig = "0" * len(sig)
    params = {"OutSum": out_sum, "InvId": str(pay["inv_id"]), "Fee": "0.00",
              "EMail": pay.get("email", ""), "SignatureValue": sig.upper(),
              "PaymentMethod": "BankCard", "IncSum": out_sum, "IncCurrLabel": "BankCardPSR"}
    params.update(pay["shp"])
    return params


def deliver_result(pay: dict, *, amount=None, bad_signature=False, repeat=1) -> list[dict]:
    """Шлёт ResultURL; пока ответ не 'OK<InvId>', повторяет. repeat>1 шлёт успешное уведомление несколько раз."""
    shop = CONFIG["shops"][pay["login"]]
    method = shop.get("result_method", "GET").upper()
    expected = f"OK{pay['inv_id']}"
    log_entries = []
    for n in range(repeat):
        for attempt, delay in enumerate((0.0,) + RETRY_DELAYS, start=1):
            if delay:
                time.sleep(delay)
            code, body = http_call(method, shop["result_url"],
                                   result_params(pay, amount=amount, bad_signature=bad_signature))
            ok = code == 200 and body == expected
            entry = {"delivery": n + 1, "attempt": attempt, "status": code, "body": body[:200], "ok": ok}
            log_entries.append(entry)
            log.info("ResultURL InvId=%s -> %s %r", pay["inv_id"], code, body[:80])
            if ok:
                break
    pay["callbacks"].extend(log_entries)
    return log_entries


def redirect_url(base: str, params: dict) -> str:
    sep = "&" if "?" in base else "?"
    return f"{base}{sep}{urllib.parse.urlencode(params)}"


def success_redirect(pay: dict) -> str:
    shop = CONFIG["shops"][pay["login"]]
    pass1, _ = passwords(shop, pay["test"])
    out_sum = fmt_sum(pay["out_sum"])
    sig = sign(shop.get("algo", "md5"), [out_sum, str(pay["inv_id"]), pass1], shp_params(pay["shp"]))
    params = {"OutSum": out_sum, "InvId": str(pay["inv_id"]), "SignatureValue": sig.upper(), "Culture": "ru"}
    params.update(pay["shp"])
    return redirect_url(shop["success_url"], params)


def fail_redirect(pay: dict) -> str:
    shop = CONFIG["shops"][pay["login"]]
    params = {"OutSum": fmt_sum(pay["out_sum"]), "InvId": str(pay["inv_id"]), "Culture": "ru"}
    params.update(pay["shp"])
    return redirect_url(shop["fail_url"], params)


PAGE = """<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Robokassa (mock)</title>
<style>body{{font-family:system-ui,sans-serif;max-width:480px;margin:40px auto;padding:0 16px}}
.box{{border:1px solid #ccc;border-radius:12px;padding:20px}}button{{font-size:16px;padding:10px 18px;border-radius:8px;border:0;cursor:pointer}}
.pay{{background:#2e9e44;color:#fff}}.cancel{{background:#eee}}.mock{{color:#a60;font-size:13px}}</style>
<div class="box"><div class="mock">⚠️ Мок Robokassa{test}</div>
<h2>Счёт №{inv_id}</h2><p>{description}</p><h1>{out_sum} ₽</h1>
<form method="post" action="/mock/pay/{inv_id}?shop={login}" style="display:inline"><button class="pay">Оплатить</button></form>
<form method="post" action="/mock/cancel/{inv_id}?shop={login}" style="display:inline"><button class="cancel">Отказаться</button></form></div></html>"""


class Handler(BaseHTTPRequestHandler):
    server_version = "MockRobokassa/1.0"

    def log_message(self, fmt, *args):  # noqa: A003
        log.info("%s %s", self.address_string(), fmt % args)

    # ---- утилиты ответа
    def send_body(self, code: int, body: str, ctype="text/html; charset=utf-8", headers=None):
        raw = body.encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(raw)))
        for k, v in (headers or {}).items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(raw)

    def send_json(self, code: int, obj) -> None:
        self.send_body(code, json.dumps(obj, ensure_ascii=False, indent=2), "application/json; charset=utf-8")

    def error_page(self, text: str) -> None:
        log.warning("payment page error: %s", text)
        self.send_body(400, f"<h2>Ошибка</h2><p>{html.escape(text)}</p>")

    def params(self) -> dict:
        parsed = urllib.parse.urlparse(self.path)
        q = {k: v[-1] for k, v in urllib.parse.parse_qs(parsed.query, keep_blank_values=True).items()}
        if self.command == "POST":
            n = int(self.headers.get("Content-Length") or 0)
            body = self.rfile.read(n).decode("utf-8") if n else ""
            q.update({k: v[-1] for k, v in urllib.parse.parse_qs(body, keep_blank_values=True).items()})
        return q

    def route(self) -> str:
        return urllib.parse.urlparse(self.path).path

    # ---- маршруты
    def do_GET(self):  # noqa: N802
        self.dispatch()

    def do_POST(self):  # noqa: N802
        self.dispatch()

    def dispatch(self):
        path = self.route()
        try:
            if path.lower() == "/merchant/index.aspx":
                return self.payment_page()
            if path.startswith("/mock/pay/") and self.command == "POST":
                return self.pay(path.rsplit("/", 1)[-1])
            if path.startswith("/mock/cancel/") and self.command == "POST":
                return self.cancel(path.rsplit("/", 1)[-1])
            if path == "/mock/payments" and self.command == "GET":
                with LOCK:
                    return self.send_json(200, [public(p) for p in PAYMENTS.values()])
            if path.startswith("/mock/payments/") and self.command == "GET":
                pay = self.find(path.rsplit("/", 1)[-1])
                return self.send_json(200, public(pay)) if pay else self.send_json(404, {"error": "not found"})
            if path == "/healthz":
                return self.send_body(200, "ok", "text/plain")
            self.send_body(404, "not found", "text/plain")
        except Exception:  # noqa: BLE001
            log.exception("handler failed")
            self.send_body(500, "internal error", "text/plain")

    def find(self, inv: str):
        shop = self.params().get("shop")
        with LOCK:
            matches = [p for (login, i), p in PAYMENTS.items()
                       if str(i) == inv and (not shop or login == shop)]
        return matches[0] if len(matches) == 1 else None

    # ---- /Merchant/Index.aspx
    def payment_page(self):
        p = self.params()
        login = p.get("MerchantLogin") or p.get("MrchLogin") or ""
        shop = CONFIG["shops"].get(login)
        if shop is None:
            return self.error_page(f"Магазин {login!r} не найден (MerchantLogin)")
        out_sum = p.get("OutSum", "")
        try:
            if float(out_sum) <= 0:
                raise ValueError
        except ValueError:
            return self.error_page(f"Неверный параметр: OutSum={out_sum!r}")
        try:
            inv_id = int(p.get("InvId") or p.get("InvoiceID") or 0)
        except ValueError:
            return self.error_page("Неверный параметр: InvId")
        if inv_id <= 0:
            return self.error_page("Неверный параметр: InvId (нужен положительный номер счёта)")

        test = p.get("IsTest") == "1"
        pass1, _ = passwords(shop, test)
        parts = [login, out_sum, str(inv_id)]
        if p.get("Receipt"):
            parts.append(p["Receipt"])          # как пришло, уже url-encoded
        parts.append(pass1)
        want = sign(shop.get("algo", "md5"), parts, shp_params(p))
        if p.get("SignatureValue", "").lower() != want:
            return self.error_page("Неверный параметр: Signature (проверьте порядок полей, Shp_* и пароль #1)")

        key = (login, inv_id)
        with LOCK:
            pay = PAYMENTS.get(key)
            if pay and pay["status"] == "paid":
                return self.error_page(f"Счёт №{inv_id} уже оплачен")
            if pay is None:
                pay = PAYMENTS[key] = {"login": login, "inv_id": inv_id, "status": "pending", "callbacks": [],
                                       "created_at": time.time()}
            pay.update(out_sum=out_sum, test=test, description=p.get("Description") or p.get("Desc") or "",
                       email=p.get("Email") or p.get("EMail") or "", shp={k: v for k, v in shp_params(p)})
        self.send_body(200, PAGE.format(
            test=" · тестовый режим" if test else "", inv_id=inv_id, login=html.escape(login),
            description=html.escape(pay["description"]), out_sum=html.escape(out_sum)))

    # ---- /mock/pay/{InvId}
    def pay(self, inv: str):
        p = self.params()
        pay = self.find(inv)
        if pay is None:
            return self.send_json(404, {"error": f"счёт {inv} не найден (или нужен ?shop=<login>)"})
        if pay["status"] != "pending" and not p.get("force"):
            return self.send_json(409, {"error": f"счёт уже в статусе {pay['status']}"})

        results = []
        if not p.get("skip_result"):
            results = deliver_result(pay, amount=p.get("amount"),
                                     bad_signature=p.get("bad_signature") == "1",
                                     repeat=int(p.get("repeat") or 1))
        delivered = any(r["ok"] for r in results)
        pay["status"] = "paid" if delivered or p.get("skip_result") else pay["status"]
        pay["paid_at"] = time.time() if pay["status"] == "paid" else None

        if "json" in p or "application/json" in (self.headers.get("Accept") or ""):
            return self.send_json(200, {"status": pay["status"], "delivered": delivered, "result_url": results,
                                        "success_redirect": success_redirect(pay)})
        self.send_body(303, "", headers={"Location": success_redirect(pay)})

    # ---- /mock/cancel/{InvId}
    def cancel(self, inv: str):
        pay = self.find(inv)
        if pay is None:
            return self.send_json(404, {"error": f"счёт {inv} не найден"})
        if pay["status"] == "pending":
            pay["status"] = "cancelled"
        if "json" in self.params():
            return self.send_json(200, {"status": pay["status"], "fail_redirect": fail_redirect(pay)})
        self.send_body(303, "", headers={"Location": fail_redirect(pay)})


def public(pay: dict) -> dict:
    return dict(pay)


def load_config(path: str) -> dict:
    with open(path, encoding="utf-8") as f:
        cfg = json.load(f)
    for login, shop in cfg["shops"].items():
        for key in ("password1", "password2", "test_password1", "test_password2", "result_url", "success_url", "fail_url"):
            if not shop.get(key):
                raise SystemExit(f"config: shops.{login}.{key} is required")
        if shop.get("algo", "md5") not in ALGOS:
            raise SystemExit(f"config: shops.{login}.algo must be one of {sorted(ALGOS)}")
    return cfg


def main() -> None:
    global CONFIG
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
    CONFIG = load_config(os.environ.get("MOCK_CONFIG", "config.json"))
    addr = ("0.0.0.0", int(os.environ.get("PORT", "8090")))
    log.info("mock robokassa on %s:%s, shops: %s", *addr, ", ".join(CONFIG["shops"]))
    ThreadingHTTPServer(addr, Handler).serve_forever()


if __name__ == "__main__":
    main()

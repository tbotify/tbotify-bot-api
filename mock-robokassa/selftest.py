#!/usr/bin/env python3
"""Самопроверка мока: поднимает мок и «payment-service»-приёмник, прогоняет сценарии.

    python3 selftest.py
"""
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

MOCK, RECV = 18090, 18091
P1, P2, T1, T2 = "p1", "p2", "tp1", "tp2"
received: list[dict] = []
mode = {"fail_first": 0}


def md5(s: str) -> str:
    return hashlib.md5(s.encode()).hexdigest()


class Receiver(BaseHTTPRequestHandler):
    """Ведёт себя как наш ResultURL-хэндлер: проверяет подпись Пароля #2, отвечает OK<InvId>."""

    def log_message(self, *a):
        pass

    def do_GET(self):
        q = {k: v[-1] for k, v in urllib.parse.parse_qs(urllib.parse.urlparse(self.path).query).items()}
        self.handle_q(q)

    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        q = {k: v[-1] for k, v in urllib.parse.parse_qs(self.rfile.read(n).decode()).items()}
        self.handle_q(q)

    def handle_q(self, q):
        shp = sorted((k, v) for k, v in q.items() if k.startswith("Shp_"))
        base = ":".join([q["OutSum"], q["InvId"], self.server.pass2] + [f"{k}={v}" for k, v in shp])
        ok = q["SignatureValue"].lower() == md5(base)
        received.append({"q": q, "sig_ok": ok, "method": self.command})
        if mode["fail_first"] > 0:
            mode["fail_first"] -= 1
            self.send_response(500); self.end_headers(); return
        body = f"OK{q['InvId']}" if ok else "bad sign"
        self.send_response(200 if ok else 400)
        self.end_headers()
        self.wfile.write(body.encode())


def call(method, url, data=None):
    req = urllib.request.Request(url, data=urllib.parse.urlencode(data).encode() if data else None, method=method)

    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *a, **k):
            return None

    opener = urllib.request.build_opener(NoRedirect)
    try:
        r = opener.open(req, timeout=15)
        return r.status, r.read().decode(), dict(r.headers)
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode(), dict(e.headers)


def pay_url(login="demo", out_sum="199.00", inv=101, test=False, shp=None, wrong=False, receipt=None):
    shp = shp or {}
    parts = [login, out_sum, str(inv)] + ([receipt] if receipt else []) + [T1 if test else P1]
    parts += [f"{k}={v}" for k, v in sorted(shp.items())]
    sig = md5(":".join(parts))
    q = {"MerchantLogin": login, "OutSum": out_sum, "InvId": str(inv), "Description": "Тест",
         "SignatureValue": "bad" if wrong else sig, **shp}
    if test: q["IsTest"] = "1"
    if receipt: q["Receipt"] = receipt
    return f"http://127.0.0.1:{MOCK}/Merchant/Index.aspx?" + urllib.parse.urlencode(q)


def check(name, cond, extra=""):
    print(("PASS " if cond else "FAIL ") + name + (f"  [{extra}]" if extra and not cond else ""))
    if not cond:
        check.failed += 1
check.failed = 0


def run(method):
    received.clear()
    cfg = {"shops": {"demo": {
        "password1": P1, "password2": P2, "test_password1": T1, "test_password2": T2, "algo": "md5",
        "result_method": method,
        "result_url": f"http://127.0.0.1:{RECV}/robokassa/demo-vpn-shop/result",
        "success_url": "http://localhost:8080/success", "fail_url": "http://localhost:8080/fail"}}}
    with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False) as f:
        json.dump(cfg, f)
    env = dict(os.environ, MOCK_CONFIG=f.name, PORT=str(MOCK))
    proc = subprocess.Popen([sys.executable, os.path.join(os.path.dirname(__file__) or ".", "server.py")],
                            env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        for _ in range(50):
            try:
                call("GET", f"http://127.0.0.1:{MOCK}/healthz"); break
            except Exception:
                time.sleep(0.1)
        print(f"--- result_method={method}")
        base = f"http://127.0.0.1:{MOCK}"

        s, body, _ = call("GET", pay_url(inv=101))
        check("valid signature -> payment page", s == 200 and "Счёт №101" in body, f"{s}")

        s, body, _ = call("GET", pay_url(inv=102, wrong=True))
        check("wrong signature -> error page", s == 400 and "Signature" in body, f"{s}")

        s, body, _ = call("GET", pay_url(inv=103, shp={"Shp_user": "5", "Shp_item": "vpn-30"}))
        check("Shp_* sorted in signature -> page", s == 200, f"{s}")

        s, body, _ = call("GET", pay_url(inv=104, receipt="%7B%22items%22%3A%5B%5D%7D"))
        check("Receipt in signature -> page", s == 200, f"{s}")

        s, body, _ = call("GET", pay_url(inv=105, test=True))
        check("IsTest=1 uses test password1", s == 200, f"{s}")
        s, body, _ = call("GET", pay_url(inv=106, test=True).replace("IsTest=1", "IsTest=0"))
        check("test signature without IsTest -> rejected", s == 400, f"{s}")

        # оплата с Shp_*: ResultURL приходит с верной подписью, ответ OK, редирект на Success
        s, body, h = call("POST", f"{base}/mock/pay/103?shop=demo")
        check("pay -> 303 to SuccessURL", s == 303 and h["Location"].startswith("http://localhost:8080/success?"), f"{s} {h.get('Location')}")
        check("ResultURL received, signature valid", len(received) == 1 and received[0]["sig_ok"], str(received))
        check("OutSum sent as 199.000000", received and received[0]["q"]["OutSum"] == "199.000000")
        check("method matches config", received and received[0]["method"] == method)
        check("Shp_* passed through", received and received[0]["q"].get("Shp_item") == "vpn-30")
        loc = urllib.parse.urlparse(h["Location"]); sq = dict(urllib.parse.parse_qsl(loc.query))
        shp = sorted((k, v) for k, v in sq.items() if k.startswith("Shp_"))
        want = md5(":".join(["199.000000", "103", P1] + [f"{k}={v}" for k, v in shp]))
        check("SuccessURL signature (password1) valid", sq.get("SignatureValue", "").lower() == want)

        s, body, _ = call("GET", f"{base}/mock/payments/103?shop=demo")
        check("status paid", json.loads(body)["status"] == "paid", body[:100])

        s, body, _ = call("GET", pay_url(inv=103))
        check("paying an already paid invoice -> error", s == 400 and "уже оплачен" in body, f"{s}")

        # отрицательные сценарии
        received.clear()
        call("GET", pay_url(inv=201))
        s, body, _ = call("POST", f"{base}/mock/pay/201?shop=demo&bad_signature=1&json=1")
        d = json.loads(body)
        check("bad_signature: receiver rejects, invoice stays pending", d["status"] == "pending" and not d["delivered"], body[:200])

        received.clear()
        call("GET", pay_url(inv=202))
        s, body, _ = call("POST", f"{base}/mock/pay/202?shop=demo&amount=1.00&json=1")
        check("amount tampered: signature still valid for tampered sum", received and received[0]["q"]["OutSum"] == "1.000000" and received[0]["sig_ok"])

        received.clear()
        call("GET", pay_url(inv=203))
        s, body, _ = call("POST", f"{base}/mock/pay/203?shop=demo&repeat=3&json=1")
        check("repeat=3 sends 3 notifications", len(received) == 3, str(len(received)))

        received.clear(); mode["fail_first"] = 2
        call("GET", pay_url(inv=204))
        s, body, _ = call("POST", f"{base}/mock/pay/204?shop=demo&json=1")
        d = json.loads(body)
        check("retries until OK (2 failures then success)", d["delivered"] and len(received) == 3, str(len(received)))

        received.clear()
        call("GET", pay_url(inv=205))
        s, body, _ = call("POST", f"{base}/mock/pay/205?shop=demo&skip_result=1&json=1")
        check("skip_result: no ResultURL call", len(received) == 0 and s == 200)

        call("GET", pay_url(inv=206))
        s, body, h = call("POST", f"{base}/mock/cancel/206?shop=demo")
        q = dict(urllib.parse.parse_qsl(urllib.parse.urlparse(h["Location"]).query))
        check("cancel -> 303 to FailURL with InvId", s == 303 and h["Location"].startswith("http://localhost:8080/fail?") and q["InvId"] == "206", f"{s}")
    finally:
        proc.terminate(); proc.wait(5)


if __name__ == "__main__":
    srv = HTTPServer(("127.0.0.1", RECV), Receiver)
    srv.pass2 = P2
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    # приёмник проверяет и обычный Пароль #2; для IsTest-платежей в сценариях выше ResultURL не вызывается
    for m in ("GET", "POST"):
        run(m)
    print("\nFAILED: %d" % check.failed if check.failed else "\nALL OK")
    sys.exit(1 if check.failed else 0)

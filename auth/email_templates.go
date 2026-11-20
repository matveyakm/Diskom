package main

import "html/template"

var emailLoginTemplate = template.Must(template.New("email-login").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Вход — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf;--accent-hover:#2459b8}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff;--accent-hover:#6aa2ff}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 6px}
p{color:var(--muted);margin:0 0 20px}
label{display:block;font-size:13px;font-weight:600;margin-bottom:6px}
input{width:100%;border:1px solid var(--line);border-radius:10px;padding:11px 12px;background:var(--card);color:var(--text);font:inherit}
input:focus{outline:2px solid color-mix(in srgb,var(--accent) 35%,transparent);border-color:var(--accent)}
button{width:100%;margin-top:14px;border:0;border-radius:10px;padding:11px 14px;background:var(--accent);color:#fff;font:inherit;font-weight:600;cursor:pointer}
button:hover{background:var(--accent-hover)}
.note{margin-top:16px;font-size:12px;color:var(--muted)}
.error{margin:0 0 16px;padding:10px 12px;border-radius:10px;background:#fde8e8;color:#a40000;font-size:13px}
@media (prefers-color-scheme:dark){.error{background:#3a1d1d;color:#ffb4b4}}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>Вход по email</h1>
<p>Введите рабочий email — мы отправим код для входа без пароля.</p>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/auth/email/login">
<input type="hidden" name="state" value="{{.State}}">
<label for="email">Email</label>
<input id="email" type="email" name="email" autocomplete="email" required autofocus placeholder="name@example.com">
<button type="submit">Отправить код</button>
</form>
<div class="note">Код действует ограниченное время. Если адрес не найден в справочнике сотрудников, письмо не отправится.</div>
</main>
</body>
</html>
`))

var emailSentTemplate = template.Must(template.New("email-sent").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Проверьте почту — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 8px}
p{color:var(--muted);margin:0 0 20px}
a{display:inline-block;border-radius:10px;padding:10px 16px;background:var(--accent);color:#fff;text-decoration:none;font-weight:600}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>Проверьте почту</h1>
<p>Если адрес зарегистрирован в справочнике сотрудников, мы отправили код для входа.</p>
<a href="/auth/login">Вернуться ко входу</a>
</main>
</body>
</html>
`))

var emailCodeTemplate = template.Must(template.New("email-code").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Введите код — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf;--accent-hover:#2459b8}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff;--accent-hover:#6aa2ff}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 6px}
p{color:var(--muted);margin:0 0 20px}
label{display:block;font-size:13px;font-weight:600;margin-bottom:6px}
input{width:100%;border:1px solid var(--line);border-radius:10px;padding:11px 12px;background:var(--card);color:var(--text);font:inherit}
input:focus{outline:2px solid color-mix(in srgb,var(--accent) 35%,transparent);border-color:var(--accent)}
button{width:100%;margin-top:14px;border:0;border-radius:10px;padding:11px 14px;background:var(--accent);color:#fff;font:inherit;font-weight:600;cursor:pointer}
button:hover{background:var(--accent-hover)}
.note{margin-top:16px;font-size:12px;color:var(--muted)}
.error{margin:0 0 16px;padding:10px 12px;border-radius:10px;background:#fde8e8;color:#a40000;font-size:13px}
@media (prefers-color-scheme:dark){.error{background:#3a1d1d;color:#ffb4b4}}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>Введите код</h1>
<p>Мы отправили код на <strong>{{.Email}}</strong>.</p>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/auth/email/verify">
<input type="hidden" name="state" value="{{.State}}">
<input type="hidden" name="challenge" value="{{.Challenge}}">
<label for="code">Код из письма</label>
<input id="code" name="code" type="text" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" required autofocus placeholder="000000">
<button type="submit">Войти</button>
</form>
<div class="note">Код действует ограниченное время и используется один раз. <a href="/auth/login">Запросить новый код</a></div>
</main>
</body>
</html>
`))

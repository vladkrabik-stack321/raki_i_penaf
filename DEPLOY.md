# Развёртывание на сервере

Инструкция для обычного Linux VPS на Ubuntu 24.04: Docker + Nginx + HTTPS. Команды ниже выполняются от `root`. Если вы работаете под пользователем с `sudo`, добавьте `sudo` перед командами.

## Что понадобится

- VPS с Ubuntu 24.04, лучше 2 ГБ RAM и 10 ГБ диска.
- Публичный IP сервера и доступ по SSH.
- Домен и доступ к его DNS (желательно). Без домена можно работать по IP, но HTTPS нормально не настроить.
- Открытые порты `22`, `80`, `443`.

Если на сервере всего 1 ГБ RAM, сборка Go-образа может не пройти. Добавьте swap:

```bash
fallocate -l 2G /swapfile
chmod 600 /swapfile
mkswap /swapfile
swapon /swapfile
echo '/swapfile none swap sw 0 0' >> /etc/fstab
```

## 1. Настройте DNS

В панели домена создайте записи:

```text
A  @    <IP сервера>
A  www  <IP сервера>
```

Проверьте, что домен уже указывает на сервер:

```bash
dig +short rakipena.ru
dig +short www.rakipena.ru
```

Оба ответа должны совпадать с IP сервера. Если домена пока нет, настройте Nginx с `server_name _;` и работайте по IP.

## 2. Установите Docker

```bash
apt update && apt upgrade -y
apt install -y ca-certificates curl
install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
chmod a+r /etc/apt/keyrings/docker.asc
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "$VERSION_CODENAME") stable" > /etc/apt/sources.list.d/docker.list
apt update
apt install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
systemctl enable --now docker
```

Проверка:

```bash
docker --version
docker compose version
```

## 3. Загрузите проект

На своём компьютере в PowerShell:

```powershell
scp -r "C:\Users\user\Desktop\Prod\raki-v-pene" root@IP_СЕРВЕРА:/opt/
```

Если папка `/opt/raki-v-pene` уже существует, предварительно удалите её или загружайте файлы через WinSCP. Папку `вырезанные функции` на сервер загружать не нужно.

Если в локальной папке уже есть `.env`, не копируйте его на сервер: там должен быть отдельный `.env` с серверным секретом.

На сервере проверьте файлы:

```bash
ls -la /opt/raki-v-pene
```

## 4. Заполните `.env`

```bash
cd /opt/raki-v-pene
cp .env.example .env
nano .env
```

Минимально измените:

```dotenv
SITE_URL=https://rakipena.ru
SESSION_SECRET=случайная-строка-минимум-32-символа
COOKIE_SECURE=false
TZ=Asia/Yekaterinburg
```

Секрет сессии можно сгенерировать командой:

```bash
openssl rand -base64 32
```

Важно:

- `.env` создавайте сразу на сервере, чтобы не получить Windows-переводы строк.
- Логина и пароля администратора в `.env` больше нет. Первый администратор создаётся в браузере на `/setup`, пароль сохраняется в SQLite в виде bcrypt-хеша.
- `COOKIE_SECURE=true` ставьте только после настройки HTTPS. Иначе вход в админку не будет сохраняться.
- До настройки HTTPS не вводите реальный пароль администратора: трафик в этот момент не шифруется.

## 5. Запустите приложение

```bash
cd /opt/raki-v-pene
docker compose up -d --build
docker compose ps
curl http://127.0.0.1:8080/api/v1/health
```

Ожидаемый ответ:

```json
{"status":"ok","service":"raki-v-pene"}
```

Посмотреть логи:

```bash
docker compose logs --tail=100 app
```

При первом запуске там будет строка со ссылкой для создания администратора:

```text
first run: open https://rakipena.ru/setup#token=... to create an administrator
```

Не открывайте её до настройки HTTPS: пароль должен передаваться только по защищённому соединению. Токен действует до перезапуска приложения или до создания администратора, поэтому ссылку нужно взять из логов после финального перезапуска (шаг 9).

Приложение слушает только `127.0.0.1:8080` — снаружи его закроет Nginx. В `docker-compose.yml` уже включён `TRUST_PROXY=true`, чтобы ограничение попыток входа работало по реальному IP клиента, а не по адресу Nginx.

## 6. Настройте Nginx

```bash
apt install -y nginx
nano /etc/nginx/sites-available/raki-v-pene
```

Вставьте конфигурацию из `deploy/nginx.conf.example` и замените домен на свой:

```nginx
server {
    listen 80;
    server_name rakipena.ru www.rakipena.ru;

    client_max_body_size 12m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Включите сайт:

```bash
ln -s /etc/nginx/sites-available/raki-v-pene /etc/nginx/sites-enabled/raki-v-pene
rm -f /etc/nginx/sites-enabled/default
nginx -t
systemctl reload nginx
```

Проверка без ожидания DNS:

```bash
curl -H "Host: rakipena.ru" http://127.0.0.1/
```

## 7. Откройте firewall

```bash
apt install -y ufw
ufw allow OpenSSH
ufw allow 'Nginx Full'
ufw enable
ufw status
```

Порт `8080` наружу открывать не нужно.

## 8. Включите HTTPS

```bash
apt install -y certbot python3-certbot-nginx
certbot --nginx -d rakipena.ru -d www.rakipena.ru
```

Certbot сам получит сертификат и предложит перенаправление с HTTP на HTTPS. Выберите перенаправление.

После этого обновите `.env`:

```dotenv
SITE_URL=https://rakipena.ru
COOKIE_SECURE=true
```

Перезапустите приложение:

```bash
docker compose up -d
```

Проверьте:

```bash
curl -I https://rakipena.ru
```

## 9. Создайте администратора

Возьмите актуальную ссылку из логов:

```bash
cd /opt/raki-v-pene
docker compose logs app | grep "setup#token" | tail -n 1
```

Если в ссылке указан `http://localhost:8080` или старый адрес, замените его на `https://rakipena.ru`, сохранив токен:

```text
https://rakipena.ru/setup#token=ВАШ_ТОКЕН
```

Откройте ссылку и создайте администратора. Пароль должен быть не короче 10 символов. После успешного создания:

- форма `/setup` перестанет работать и будет перенаправлять на `/admin`;
- вход в админку: `https://rakipena.ru/admin`;
- логин и пароль можно будет менять в разделе «Сотрудники».

Ссылку с токеном никому не передавайте. Если токен потерялся, перезапустите приложение, пока администратор ещё не создан:

```bash
docker compose restart app
docker compose logs app | grep "setup#token" | tail -n 1
```

Если база уже была создана раньше и в ней есть сотрудники, `/setup` сразу перенаправит на `/admin`, а пароль меняется в разделе «Сотрудники».

## 10. Обновления сайта

Загрузите изменённые файлы через WinSCP или `scp`, не удаляя `.env` и Docker-тома. Затем:

```bash
cd /opt/raki-v-pene
docker compose up -d --build
docker compose logs --tail=50 app
```

Если используете Git:

```bash
cd /opt/raki-v-pene
git pull
docker compose up -d --build
```

Никогда не выполняйте `docker compose down -v` на рабочем сервере: флаг `-v` удаляет базу, загрузки и резервные копии.

## 11. Резервные копии

Самый простой способ — админ-панель, раздел «Резервная копия»: скачайте файл `.db` и сохраните его не на сервере.

Полная копия данных через Docker:

```bash
mkdir -p /opt/backups
docker volume ls | grep raki
docker run --rm -v raki-v-pene_raki_data:/data -v /opt/backups:/backup alpine tar czf /backup/raki-db-$(date +%F).tar.gz -C /data .
docker run --rm -v raki-v-pene_raki_uploads:/data -v /opt/backups:/backup alpine tar czf /backup/raki-uploads-$(date +%F).tar.gz -C /data .
```

Имена томов могут отличаться, если вы меняли `name` в `docker-compose.yml`. Проверьте их командой `docker volume ls`.

## Если что-то не работает

- **502 Bad Gateway** — приложение не запущено. Проверьте `docker compose ps`, `docker compose logs app` и healthcheck.
- **В админку не получается войти** — на HTTP должно быть `COOKIE_SECURE=false`, на HTTPS — `true`. После изменения `.env` выполните `docker compose up -d`.
- **Certbot не выдаёт сертификат** — проверьте DNS, что порт 80 открыт и Nginx запущен.
- **Сборка падает из-за памяти** — добавьте swap или увеличьте RAM VPS.
- **Порт 8080 занят** — измените `APP_PORT` в `.env` и перезапустите контейнер.
- **Нужно посмотреть сайт до настройки Nginx** — сделайте SSH-туннель со своего компьютера:

  ```powershell
  ssh -L 8080:127.0.0.1:8080 root@IP_СЕРВЕРА
  ```

  Затем откройте `http://localhost:8080` на своём компьютере.

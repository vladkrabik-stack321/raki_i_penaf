# Запуск в учебном контейнере

Этот вариант не использует Docker: в `/work` загружается готовый Linux-бинарник, сервис слушает `0.0.0.0:8000`, снаружи открыт адрес <http://203.31.40.200:8009>.

## Подключение

Ключ `team9-key` должен быть доступен только владельцу. В Windows:

```powershell
icacls .\team9-key /inheritance:r
icacls .\team9-key /grant:r "$($env:USERNAME):(R)"
```

`ssh -J` не передаёт `-i` на промежуточный сервер, поэтому ключ указывается и для jump-host:

```powershell
$key = "C:\путь\к\team9-key"
$proxy = "ssh -i $key -o BatchMode=yes -W %h:%p team9@203.31.40.200"
ssh -i $key -o "ProxyCommand=$proxy" -p 2209 student@127.0.0.1
```

В Linux/macOS:

```bash
chmod 600 team9-key
ssh -i team9-key -o ProxyCommand="ssh -i team9-key -W %h:%p team9@203.31.40.200" -p 2209 student@127.0.0.1
```

## Сборка и загрузка

На Windows:

```powershell
cd C:\Users\user\Desktop\Prod\raki-v-pene

$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w" -o raki-v-pene .

tar -czf raki-deploy.tar.gz raki-v-pene data/menu_seed.json deploy/start.sh

scp -i $key -o "ProxyCommand=$proxy" -P 2209 `
  raki-deploy.tar.gz student@127.0.0.1:/work/
```

На сервере:

```bash
cd /work
tar -xzf raki-deploy.tar.gz
mkdir -p data uploads backups
cp deploy/start.sh start.sh
chmod +x raki-v-pene start.sh
```

## Настройки

Создайте `/work/.env`:

```bash
cd /work
umask 077
cat > .env <<EOF
SITE_URL=http://203.31.40.200:8009
SESSION_SECRET=$(openssl rand -base64 32)
COOKIE_SECURE=false
TRUST_PROXY=false
TZ=Asia/Yekaterinburg
EOF
chmod 600 .env
```

`deploy/start.sh` сам прочитает `.env` и выставит пути к базе, загрузкам и резервным копиям.

## Запуск

```bash
cd /work
nohup sh ./start.sh > /work/app.log 2>&1 &
echo $! > /work/app.pid
```

Проверка внутри контейнера:

```bash
curl http://127.0.0.1:8000/api/v1/health
```

Снаружи:

```bash
curl http://203.31.40.200:8009/api/v1/health
```

Ссылка для создания первого администратора:

```bash
grep "setup#token" /work/app.log | tail -n 1
```

Откройте её в браузере. После создания администратора ссылка перестанет действовать. Токен меняется при каждом перезапуске, пока администратор не создан.

## Обновление

```bash
cd /work
kill "$(cat app.pid)" 2>/dev/null || true
pkill -x raki-v-pene 2>/dev/null || true
```

Загрузите новый `raki-deploy.tar.gz`, распакуйте, снова выполните `chmod +x` и запустите через `nohup`. Файлы `.env`, `data/`, `uploads/` и `backups/` при этом не удаляйте.

## Важно

- Сайт работает по HTTP без шифрования. Не используйте для админки пароль, который уже где-то применяется.
- Порт `8000` слушает контейнер, наружу он опубликован как `8009`.
- Если процесс завершился, смотрите `/work/app.log`.
- После перезапуска контейнера процесс нужно запустить снова: `cd /work && nohup sh ./start.sh > /work/app.log 2>&1 &`.

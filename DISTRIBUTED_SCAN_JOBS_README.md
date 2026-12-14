# CheckRKNTools — Distributed Scan Jobs

Это **инкрементальный patch поверх уже применённого и проверенного Agent Registry / Enrollment**. Он не включает повторно регистрацию агентов.

## Что добавлено

- Таблица `scan_jobs` и миграция `002_scan_jobs`.
- Ручное создание/просмотр заданий через `checkrkn-server jobs create|list` и меню `run.sh`.
- Получение заданий агентом через polling API.
- Lease: 2 минуты на получение/подтверждение старта, 60 минут после подтверждения старта.
- Attempt fencing: старый экземпляр агента не может завершить уже переизданную попытку.
- Один активный job на агента; параллельные claims сериализуются advisory lock.
- Запуск существующего `ip_checker` через `exec.CommandContext`, без shell.
- Проверка отчёта сервером: ровно назначенные IP/port пары, без отсутствующих, лишних и дублирующихся результатов.
- Локальный JSON spool с правами `0600`; файл удаляется только после подтверждения сервера.
- Атомарное сохранение `scans`, `results` и статуса job одной транзакцией с `pgx.CopyFrom`.
- Сохранение server receive time, client scan-start time и времени source-network snapshot отдельно.
- Необязательный Scheduler с UTC слотами `04:00`, `12:00`, `20:00`; по умолчанию выключен.

## Базовая топология

- TimescaleDB: `192.168.88.119:5432`.
- Control Plane (`media`): `192.168.88.166:8080`.
- Test Agent (`cloud`): `192.168.88.197`.

Агенту не нужен доступ к PostgreSQL. Только сервер подключается к БД. Для тестовой LAN допускается HTTP между `cloud` и `media` с явным `allow_insecure_http: true`; для любых удалённых клиентов нужен HTTPS.

## Применение

1. Перейдите в checkout, в котором уже успешно применён Agent Registry patch и прошли `go test ./...`, `go test -race ./...`, `go vet ./...`.
2. Создайте отдельную ветку от текущего состояния с Agent Registry. Не переключайтесь на старый `main`, если там нет этих изменений.

   ```bash
   git switch -c feat/distributed-scan-jobs
   git status --short
   ```

3. Сделайте дамп TimescaleDB до миграции:

   ```bash
   pg_dump -h 192.168.88.119 -U checkrkn -d checkrkntools \
     -Fc -f "checkrkntools-before-jobs-$(date +%F-%H%M%S).dump"
   ```

4. Скопируйте `checkrkntools-distributed-jobs.patch` в корень репозитория и выполните:

   ```bash
   git apply --check checkrkntools-distributed-jobs.patch
   git apply checkrkntools-distributed-jobs.patch

   gofmt -w ip_checker.go agent server bot pkg
   git diff --check
   ```

   Patch рассчитан на Agent Registry baseline. Если `git apply --check` не проходит, остановитесь и не используйте `--3way` / `--reject`.

5. Не делайте `git add .`: локальные `ips.txt`, `lists.zip`, `config.yaml`, `.env`, MMDB и отчёты должны оставаться вне коммита.

## Сборка

На `media` (Go 1.27.3 или новее, как требует `go.mod`):

```bash
cd ~/CheckRKNTools

go test ./...
go test -race ./...
go vet ./...

make build-server build-agent
go build -o ip_checker .
```

Скопируйте scanner binary на `cloud` (пример для пользователя `cloud`):

```bash
scp ./ip_checker cloud@192.168.88.197:/tmp/ip_checker
ssh cloud@192.168.88.197 \
  'sudo install -o root -g root -m 0755 /tmp/ip_checker /usr/local/bin/ip_checker && rm -f /tmp/ip_checker'
```

Агент должен быть настроен на абсолютный путь `/usr/local/bin/ip_checker`. Наличие только `checkrkn-agent` недостаточно — ему нужен scanner binary.

## Конфигурация сервера на media

В существующем `config.yaml` должны быть корректные разделы `database` и `server` (не создавайте повторные YAML keys):

```yaml
server:
  listen_addr: "192.168.88.166:8080"
  public_url: ""

job_scheduler:
  enabled: false
  target_file: "/opt/CheckRKNTools/targets-approved.txt"
  times_utc: ["04:00", "12:00", "20:00"]
  profile: "standard"
  ports: [443]
  domain: "youtube.com"
  timeout: "3s"
  workers: 20
  throttle_samples: 5
  throttle_interval: "50ms"
  run_timeout: "30m"
```

Оставьте `enabled: false` для первого ручного теста. `target_file` используется только Scheduler; ручная задача принимает файл через CLI. Если конфигурация лежит в `/etc`, задавайте абсолютный путь к target file или положите файл рядом с конфигурацией.

```bash
chmod 600 config.yaml
```

Проверьте UFW на `media`: разрешите TCP/8080 только с `192.168.88.197/32`. Сервер и база должны быть доступны независимо: `media -> 192.168.88.119:5432`, `cloud -> 192.168.88.166:8080`.

## Первый ручной тест

Создайте на `media` маленький список из 2–5 IP/портов, проверять которые вы вправе. Не используйте сразу большой общий список.

```bash
install -d -m 0750 reports
nano targets-test.txt
```

Пример формата файла:

```text
# Только разрешённые для мониторинга публичные адреса
203.0.113.10 443
198.51.100.20 443
```

Замените примеры выше реальными адресами, которые вы контролируете или на проверку которых получили разрешение. Документационные IP из примера не являются реальными тестовыми целями.

Создайте задачу, закреплённую за уже зарегистрированным `test-agent-01`:

```bash
./checkrkn-server jobs create --config config.yaml \
  --file targets-test.txt \
  --agent-id AGENT_UUID \
  --profile quick --ports 443 --timeout 3s \
  --workers 5 --run-timeout 5m
```

Получить UUID можно через:

```bash
./checkrkn-server agents list --config config.yaml
```

На `cloud` в конфигурации агента проверьте:

```yaml
server:
  url: "http://192.168.88.166:8080"

agent:
  name: "test-agent-01"
  state_file: "/home/cloud/.local/state/checkrkn-agent/state.json"
  enrollment_token_file: "/home/cloud/.local/state/checkrkn-agent/enrollment.token"
  heartbeat_interval: "10s"
  network_poll_interval: "1m"
  job_poll_interval: "5s"
  checker_binary: "/usr/local/bin/ip_checker"
  spool_dir: "/home/cloud/.local/state/checkrkn-agent/spool"
  allow_insecure_http: true
```

Не удаляйте существующий `state.json`: он содержит идентичность зарегистрированного агента. Если агент уже запущен, перезапустите его после изменения конфигурации.

На `media` запустите сервер, затем на `cloud` агент. На `media` проверяйте:

```bash
./checkrkn-server jobs list --config config.yaml
```

Успешное завершение должно перевести job в `completed`; отчёт сохраняется в БД, а spool-файл агента удаляется только после ACK.

## SQL-проверки на TimescaleDB

```sql
SELECT id, status, attempt_count, assigned_agent_id, scan_id,
       created_at, completed_at, failure_reason
FROM scan_jobs
ORDER BY created_at DESC
LIMIT 10;

SELECT id, time, client_timestamp, source_network_observed_at,
       agent_id, source_ip, source_asn, source_provider_label
FROM scans
ORDER BY time DESC
LIMIT 10;

SELECT time, scan_id, ip, port, is_alive, tcp_handshake_ms,
       dpi_tls_client_behavior_diff, dpi_sni_behavior_diff
FROM results
ORDER BY time DESC
LIMIT 20;

SELECT observed_at, client_observed_at, agent_id, public_ipv4,
       asn, asn_org, provider_label
FROM agent_network_observations
ORDER BY observed_at DESC
LIMIT 20;
```

## Включение расписания

Только после успешного ручного цикла включите `job_scheduler.enabled: true`. Планировщик создаёт отдельную immutable job для каждого агента, у которого heartbeat был получен за последние 15 минут; есть 10-минутное окно catch-up, а уникальный ключ в БД не позволяет создавать дубликаты слота.

**Не включайте массовый Scheduler до подключения локального GeoLite2.** Текущий `ip_checker` всё ещё делает внешний GeoIP API-запрос для каждой цели; при большом числе IP и агентов это может упереться в лимиты провайдера. Это отдельная следующая задача.

## Проверки и ограничения

- Локально проверены: `gofmt`, `bash -n run.sh`, YAML syntax, `git diff --check`, форма `CopyFrom` (27 колонок/27 значений), `git apply --check` на чистой копии Agent Registry baseline и тесты `pkg/models` в изолированном модуле.
- Полный `go test ./...`, `go test -race ./...`, `go vet ./...` и сборка всего проекта в моей среде не выполнены: установлен Go 1.23.2, проект требует Go 1.27.3, а скачивание toolchain с `proxy.golang.org` блокируется DNS.
- Планировщик в этом инкременте есть, но по умолчанию выключен.
- Пока поддерживаются IP-цели, не произвольные URL/FQDN. DNS target registry, версионирование target sets и LLM/JSONL dataset pipeline остаются отдельными этапами.
- Перед подключением агентов вне доверенной LAN нужно выставить HTTPS с проверкой сертификата. Не передавайте постоянные agent credentials по открытому HTTP.

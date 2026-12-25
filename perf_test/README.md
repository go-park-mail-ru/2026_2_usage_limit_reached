# Нагрузочное тестирование постов

Основная сущность Posty — опубликованный пост. Сценарии: создание постов
(`POST /posts`) и чтение первой страницы ленты (`GET /feed?limit=20&sort=new`).
В тестовом стенде запросы поступают непосредственно в Content. Публичные
маршруты доступны с префиксом `/api`. Генератор нагрузки — Vegeta 12.12.0.

## Результаты

Статический прогон от 25.12.2026:

- ВМ: 1 vCPU, 3,8 ГиБ RAM; во время прогона работали тестовые, а не production-контейнеры.
- Compose-проект: `ulr-perf`.
- Код: коммит `69908f5`, исходная схема из 44 миграций ([init.sql](init.sql)).
- Данные: 100 авторов, seed 42, 100 000 опубликованных постов без вложений.
- Нагрузка: 20 RPS; чтение в течение 60 с; таймаут запроса 10 с.
- Прогон: `20261224T225726.184848Z-suite`.

| Метрика | POST /posts | GET /feed |
| --- | ---: | ---: |
| Заданный RPS | 20 | 20 |
| Запросы | 100 000 | 1 200 |
| HTTP 200 | 100 000 | 58 |
| Ошибки | 0 | 1 142 |
| Доля ошибок | 0% | 95,17% |
| Фактический RPS | 20,00 | 17,14 |
| Успешный RPS | 20,00 | 0,83 |
| p50, мс | 12,27 | 10 000,72 |
| p95, мс | 36,07 | 10 001,45 |
| p99, мс | 67,38 | 10 001,92 |
| Длительность, с | 5 000,37 | 70,01 |

Запись 100 000 постов заняла 83 мин 20 с. В БД проверены количество записей,
уникальность и соответствие UUID ответам API. Пропущенных и лишних записей
нет ([проверка данных](evidence/baseline-static/post-check.json)).

Чтение при 20 RPS: 1 142 запроса завершились клиентским таймаутом до получения
HTTP-заголовков. Фактическая длительность 70,01 с включает ожидание последних
ответов. Перцентили рассчитаны по всем запросам, включая таймауты.

![RPS, задержки и доля успешных запросов](evidence/baseline-static/charts/http-summary.svg)

### Анализ чтения

![CPU ВМ и контейнеров](evidence/baseline-static/charts/feed-cpu.svg)

Средняя загрузка CPU ВМ составила 89,8%, максимум — 100%.
PostgreSQL использовал в среднем 70,17% одного ядра, Content — 8,92%.
За интервал сбора статистики PostgreSQL создал 251 временный файл общим
объёмом 2,87 ГиБ. Среднее время выполнения основного SQL-запроса по
`pg_stat_statements` — 1 764,94 мс (101 зарегистрированный вызов).
Эта выборка не включает все клиентские таймауты.

![Память тестовых контейнеров](evidence/baseline-static/charts/feed-container-memory.svg)

Максимальный working set PostgreSQL составил 315,20 МиБ, Content — 38,02 МиБ.
Контейнеры продолжили работать после завершения теста.

[EXPLAIN ANALYZE исходного запроса](evidence/baseline-static/explain-feed.json),
снятый без HTTP-нагрузки: 299,308 мс. Несмотря на LIMIT 21 (20 постов и строка
для курсора), PostgreSQL сканирует практически все 100 000 строк и сортирует
результат по `published_at DESC, id DESC` с использованием временных файлов.
Проверки доступа и подсчёт комментариев выполняются для итоговой выборки.

Для устранения полной сортировки подходит частичный B-tree индекс:

```sql
CREATE INDEX idx_post_timed_feed
    ON post (published_at DESC, id DESC)
    WHERE status = 'published';
```

Индекс соответствует порядку ленты и условию опубликованности, в том числе
для выборки с keyset-курсором. Ожидаемый эффект —
сокращение числа прочитанных строк и отказ от полной сортировки. Индекс
увеличивает стоимость записи и объём хранения.

Прогон остановился после сценария feed (код 1); поиск и основной динамический
профиль не запускались. Индекс не применён, повторный замер не выполнен.
Для сравнения до и после оптимизации требуется отдельная ВМ.

[Детальные результаты, дерево плана и исходные файлы](evidence/baseline-static/README.md).
Временные ряды в приложении представлены для CPU ВМ и CPU/RAM контейнеров
при чтении. Сводка HTTP содержит оба сценария.

## Требования к стенду

**Запуск нагрузочных тестов на production VM запрещён.** Нужна отдельная
Linux-ВМ без сторонней нагрузки. Тестовые контейнеры, сеть и тома изолированы
Compose-проектом `ulr-perf`; отдельный проект не изолирует вычислительные
ресурсы машины.

- Docker Engine, Docker Compose ≥ 2.24.4.
- Go согласно `go.mod`, Make, Git, `free`, `findmnt`.
- Vegeta 12.12.0: `make -C perf_test tools` проверяет версию или устанавливает
  бинарник в `perf_test/bin/` без изменения PATH.

Команды выполняются из корня репозитория в Bash (на Windows — WSL).
Стенд использует `docker-compose.yaml`, `perf_test/compose.yaml` и
`perf_test/test.env`. Настройки нагрузки — в [config.yaml](config.yaml).
Production-конфигурация и база данных не используются.

## Запуск

```bash
make -C perf_test tools
make -C perf_test doctor
make -C perf_test benchmark
```

`doctor` проверяет утилиты, версию Compose, конфигурацию, профили и принадлежность
ресурсов. Команда не создаёт и не удаляет ресурсы. Для проверки существующего
стенда с последующим сбросом: `make -C perf_test doctor RESET=1`.

`benchmark` выполняет preflight, запускает PostgreSQL и миграции, импортирует
определения RabbitMQ, запускает сервисы и мониторинг. После проверки готовности
Identity, Content и источников метрик генератор создаёт авторов и запросы
к API. После записи и обработки outbox проверяются данные, затем выполняются
сценарии чтения. В режиме `both` тестовые тома сбрасываются между статическим
и динамическим профилями.

При наличии работающих контейнеров другого Compose-проекта на том же Docker
Engine эксперимент не запускается. При ошибке результаты и тестовый стенд
сохраняются. После успешного прогона контейнеры останавливаются, тома остаются.

### Конфигурация

Значения из `config.yaml` переопределяются параметрами Make.

| Параметр | Назначение | По умолчанию |
| --- | --- | --- |
| AUTHORS | Число авторов | 100 |
| POSTS | Число постов | 100000 |
| SEED | Seed генератора | 42 |
| MODE | static / dynamic / both | both |
| RATE | RPS статического профиля | 100 |
| SECONDS | Длительность чтения, с | 60 |
| MAX_WORKERS | Максимум воркеров Vegeta | 256 |
| SETTLE | Пауза до и после нагрузки, с (не менее 10) | 15 |
| WRITE_PROFILE | Ступени записи (RPS:посты) | вычисляется из RATE и POSTS |
| READ_PROFILE | Ступени чтения (RPS:секунды) | вычисляется из RATE и SECONDS |
| CONFIG | Другой YAML-файл, путь от корня или абсолютный | perf_test/config.yaml |
| RESET | Разрешение сброса существующих тестовых томов | 0 |
| KEEP_RUNNING | Оставить стенд после успешного benchmark | 0 |

При RATE=100 динамический профиль по умолчанию: 50, 100, 200 и 400 RPS,
по 25 000 постов на ступень. RPS подбирается для конкретной ВМ.
Для пробного прогона:

```bash
make -C perf_test benchmark MODE=static AUTHORS=3 POSTS=100 RATE=5 SECONDS=30
```

Для статического профиля исходного эксперимента на чистой отдельной ВМ:

```bash
make -C perf_test benchmark MODE=static AUTHORS=100 POSTS=100000 RATE=20 SECONDS=60 SETTLE=15
```

Пользовательские ступени задаются в `load.dynamic`:

```yaml
dynamic:
  write:
    - {rps: 50, posts: 25000}
    - {rps: 100, posts: 75000}
  read:
    - {rps: 50, duration: 60s}
    - {rps: 100, duration: 60s}
```

Либо параметрами `WRITE_PROFILE=50:25000,100:75000` и
`READ_PROFILE=50:60,100:60`. Сумма постов должна равняться POSTS.
Для автоматического расчёта при изменении RATE или POSTS удалить список
из YAML либо задать `WRITE_PROFILE= READ_PROFILE=`.
RESET и KEEP_RUNNING передаются только при запуске.

### Отдельные сценарии

```bash
make -C perf_test start
make -C perf_test write AUTHORS=3 POSTS=100 RATE=20
make -C perf_test read POSTS=100 SCENARIO=feed RATE=20 SECONDS=30
make -C perf_test read POSTS=100 SCENARIO=common PROFILE=20:30,40:30
```

`SCENARIO`: feed, common, rare, title. Все запросы чтения получают первую
страницу ленты (sort=new, limit=20) без авторизации. До и после теста
ID и порядок выдачи сверяются с PostgreSQL. Чтение требует ровно POSTS
записей; сбрасывать БД между сценариями не нужно.

На запись принимается только пустой тестовый стенд. Ступени выполняются
последовательно с отдельными диапазонами targets, без циклического повтора
и автоматического повтора POST после ошибки. `PROFILE` для записи
задаётся в виде RPS:посты, для чтения — RPS:секунды.

```bash
make -C perf_test write POSTS=100000 PROFILE=50:25000,100:25000,200:25000,400:25000
make -C perf_test read SCENARIO=rare PROFILE=50:60,100:60,200:60,400:60
```

Это примеры профилей. Для повторного запуска с очищением только тестового
стенда:

```bash
make -C perf_test benchmark RESET=1
# или отдельно
make -C perf_test reset CONFIRM=ulr-perf
make -C perf_test start
```

RESET удаляет тома проекта ulr-perf, включая историю Prometheus. Каталог
результатов сохраняется. `make -C perf_test stop` останавливает тестовые
контейнеры без удаления данных. `make -C perf_test prepare` запускает
PostgreSQL 16, применяет миграции и включает pg_stat_statements. Исходный
init.sql создаётся при отсутствии файла и не перезаписывается.

## Генерация данных

```bash
make -C perf_test generate AUTHORS=100 POSTS=100000 SEED=42
```

Команда выполняется на запущенном тестовом стенде. Генератор регистрирует
пользователей через Identity, создаёт авторов, получает JWT и CSRF-токены.
Gofakeit формирует воспроизводимые заголовки и тексты. Email и username
уникальны для seed и номера автора. Авторы распределены равномерно, посты
открытые, опубликованные, без вложений.

Тестовые маркеры поиска:

| Сценарий | Маркер | Поле | Доля постов |
| --- | --- | --- | ---: |
| common | perffrequent | body | 10% |
| rare | perfrare | body | 0,1% |
| title | perftitle | title | 5% |

Targets хранятся в `perf_test/targets/posts.jsonl`. Генерация этого файла
сама по себе не создаёт посты; записи создаёт Vegeta через API. Для разных
диапазонов используются OFFSET и POSTS при неизменных SEED и AUTHORS.
Например, OFFSET=1000 POSTS=1000 задаёт номера 1000–1999.
TARGETS=perf_test/targets/batch-2.jsonl сохраняет отдельный файл.
Сессионные данные не коммитятся; при истечении срока токенов файл
формируется заново. Служебный результат Vegeta `no targets to attack`
в статистику HTTP-ошибок не включается.

## Метрики и результаты

Prometheus опрашивает источники раз в 5 с. PostgreSQL-метрики собирает
postgres_exporter под ролью perf_monitor, метрики хоста — node-exporter.
CPU/RAM пяти тестовых контейнеров собираются через Docker Engine Stats API
(working set = usage минус неактивный файловый кеш).

- Grafana: http://127.0.0.1:13001, дашборд «Нагрузочное тестирование постов».
- Prometheus: http://127.0.0.1:19090/targets.
- PostgreSQL: localhost:15432.
- Описание метрик: [monitoring/metrics.json](monitoring/metrics.json).

Перед созданием постов авторизованный GET
`/profile/me/statistics/posts?period=all&sort=donations_desc&timezone=UTC`
прогревает gRPC-соединения Content с Identity и Monetization. При 500/503
повторяется этот запрос, а не POST. Генерация и прогрев не входят в замер.
Перед чтением ожидается публикация outbox (до трёх минут). Если источники
метрик не готовы, нагрузка не запускается. Отсутствующие ряды фиксируются
в missing-metrics.json.

Результаты сохраняются в `perf_test/results/<id>-suite/`.

| Файл | Содержимое |
| --- | --- |
| suite.json, summary.csv | Статус, профили, сводка RPS и задержек |
| settings.json, postgres-settings.json, environment.txt | Параметры и окружение |
| environment.json, schema.sql | Условия эксперимента и DDL профиля |
| step-*/attack.bin, requests.jsonl, vegeta.json, summary.json | Результаты Vegeta по ступеням |
| step-*/db-before.json, db-after.json, db-delta.json | Снимки и дельта SQL-статистики |
| metric-*.json, intervals.json | Временные ряды и интервалы измерений |
| container-stats.csv | CPU и память контейнеров |
| db.log, services.log, db-errors.json | Логи и ошибки PostgreSQL по SQLSTATE |
| post-check.json | Количество, UUID, пропущенные и дублирующиеся посты |
| feed-check-before.json, feed-check-after.json | Проверка результатов чтения |
| explain.json | EXPLAIN (ANALYZE, BUFFERS) после замера |

Успех — HTTP 200 без ошибки транспорта (для POST дополнительно проверяется
UUID ответа). Фактический RPS — число запросов / полная длительность
сценария. Успешный RPS — успешные запросы / длительность. Среднее время SQL —
дельта суммарного времени / дельта вызовов. Временные блоки
pg_stat_statements измерены в блоках PostgreSQL, temp_bytes — в байтах;
shared reads могут обслуживаться кешем ОС.

Автоматический отчёт по завершённому suite (`status=passed`):

```bash
make -C perf_test report RUN=perf_test/results/20261224T120000.000000Z-suite
make -C perf_test report RUN=perf_test/results/20261224T120000.000000Z-suite OUT=perf_test/report/baseline
```

Имена каталогов в примерах условные; RUN указывает каталог фактического прогона. Команда читает сохранённые
файлы, формирует README, таблицы и SVG; Docker не требуется.
Для исходного прогона с кодом 1 отчёт собран отдельно из сохранённых данных.
Сырые HTTP-запросы, токены, логи и бинарные результаты в Git не включаются.

## Сравнение схем

Для измерения эффекта оптимизации требуется одинаковая тестовая машина,
конфигурация нагрузки, данные и настройки инфраструктуры. В
environment.json фиксируются версии инструментов, ресурсы, параметры диска,
образы контейнеров, лимиты и хеши измерительного кода. DDL профилей
сохраняется отдельно от исходного init.sql.

Запуск кандидата с проверкой условий успешного baseline:

```bash
make -C perf_test benchmark RESET=1 BASELINE=perf_test/results/20261224T120000.000000Z-suite
make -C perf_test compare BASELINE=perf_test/results/20261224T120000.000000Z-suite CANDIDATE=perf_test/results/20261224T180000.000000Z-suite
```

Имена каталогов условные. Параметры нагрузки и хоста проверяются до сброса;
образы инфраструктуры, лимиты и PostgreSQL — перед нагрузкой. Расхождения
фиксируются в comparison.json. Для эксперимента с изменёнными настройками
СУБД используется `ALLOW_PG_SETTINGS=work_mem,shared_buffers`; изменение
версии PostgreSQL не допускается. Сравнение можно выполнить без запущенного
стенда.

## Проверки и исходный код

```bash
make -C perf_test test-generators
make -C perf_test test-benchmark
make -C perf_test test-report
make -C perf_test test-integration
```

Интеграционные тесты создают отдельные временные PostgreSQL-базы, применяют
миграции, создают 3 автора и 12 постов, проверяют outbox, search_text и поиск.
После тестирования временные базы удаляются. Для запуска на локальном
PostgreSQL допустим PERF_TEST_DATABASE_URL (postgres://perf@loopback:port/ulr_perf
с правом CREATE DATABASE) и PERF_TEST_VEGETA. Для явного выбора версии Vegeta
используется VEGETA=/absolute/path/to/vegeta.

| Путь | Назначение |
| --- | --- |
| cmd/generate | Генерация авторов и targets |
| cmd/benchmark/experiment.go | Управление экспериментом |
| cmd/benchmark/scenario.go | Запись и чтение |
| cmd/benchmark/docker_stand.go | Подготовка стенда |
| cmd/benchmark/environment.go | Проверки сопоставимости |
| cmd/benchmark/metrics.go | Сбор SQL-метрик, Prometheus и логов |
| cmd/benchmark/docker_stats.go | CPU/RAM контейнеров |
| internal/loadtest/vegeta.go | Запуск и разбор результатов Vegeta |
| cmd/report | Генерация отчётов |

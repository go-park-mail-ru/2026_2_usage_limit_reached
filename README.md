# 2026_2_usage_limit_reached
Бэкэнд-репозиторий проекта Patreon команды Usage limit reached

## Окружение приложения и БД

- PostgreSQL 16; сервисы написаны на Go (версия из `go.mod`), используют драйвер pgx v5 и пул `pgxpool`.
- Приложение и БД запускаются в Docker Compose и подключаются по внутренней сети Compose: сервисы `identity`, `content` и `monetization` используют `db`.
- В обычном развёртывании предполагается по одному экземпляру каждого приложения. Identity обслуживает регистрацию, аутентификацию и профили; content — посты, вложения, лайки и доступ; monetization — донаты, платежи и подписки. Все сервисы работают с PostgreSQL.
- Требования по времени ответа не заданы. Для этой работы приняты **предположения**, а не измеренные SLO: чтение p95 ≤ 300 мс, запись p95 ≤ 500 мс.

## Переменные окружения и запуск

Создайте локальный `.env` на основе `.env.example` и замените все `CHANGE_ME` отдельными случайными значениями. Пароль администратора БД используется только при инициализации PostgreSQL, миграциях и выдаче прав. Сервисы приложения подключаются как `identity_app`, `content_app` и `monetization_app`; их пароли задаются в `IDENTITY_APP_PASSWORD`, `CONTENT_APP_PASSWORD` и `MONETIZATION_APP_PASSWORD`.

```sh
cp .env.example .env
```

Создайте локальный S3-конфиг из шаблона и задайте те же ключи, что в `.env`:

```sh
cp configs/s3.example.json configs/s3.json
```

В `configs/s3.json` замените `REPLACE_WITH_S3_ACCESS_KEY` и `REPLACE_WITH_S3_SECRET_KEY` значениями `S3_ACCESS_KEY` и `S3_SECRET_KEY`. Файл `configs/s3.json` игнорируется Git и не должен попадать в коммиты.

Запуск после заполнения локальных конфигураций:

```sh
docker compose up --build -d
```

`db_migrate` применяет миграции от имени администратора `POSTGRES_USER`, затем `db_grants` запускает `database/admin/roles.sql`. `MIGRATE_DATABASE_URL` должен содержать именно `POSTGRES_USER` и его пароль; пароль в URL нужно percent-encode. Приложения и `post-search-backfill` ждут успешного завершения `db_grants`.

`docker compose` сам читает `.env` для подстановки переменных Compose. Для запуска `make backfill-search-text` непосредственно на хосте переменные нужно также экспортировать в окружение процесса: `POSTGRES_HOST` (адрес отдельной БД, доступной с хоста), `POSTGRES_PORT`, `POSTGRES_USER=content_app`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `POSTGRES_SSLMODE`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `JWT_SECRET` и `CSRF_SECRET`. Backfill загружает и валидирует общий content-конфиг, поэтому требует S3/JWT/CSRF параметры даже без прямого обращения к этим сервисам. Compose не публикует порт PostgreSQL на хост; для этой БД запускайте backfill в профиле: `docker compose --profile backfill run --rm post-search-backfill`.

## Сервисные роли PostgreSQL

Роли создаются и настраиваются идемпотентным скриптом [`database/admin/roles.sql`](database/admin/roles.sql). Он получает пароли из окружения процесса `psql`; паролей в SQL-файле нет. Скрипт удаляет прежние права приложений на таблицы, отзывает у `PUBLIC` права на подключение к БД и `CREATE` в схеме `public`, затем выдаёт только `CONNECT`, `USAGE` и указанные ниже права на таблицы.

| Роль | Выданные права и зачем они нужны |
| --- | --- |
| `identity_app` | `"user"`: `SELECT` для входа/профиля, `INSERT` для регистрации, `UPDATE (nickname, avatar_key)` для изменения профиля и загрузки аватара. `author`: `SELECT` для чтения авторов, `INSERT` при включении авторского профиля, `UPDATE (bio, category)` для его редактирования. |
| `content_app` | `post`: `SELECT` для ленты/постов, `INSERT` при создании, `DELETE` при удалении, `UPDATE (title, body, search_text, status, cover_media_id, published_at, publication_ends_at, updated_at, likes_count)` при редактировании, backfill и обработке истёкших постов. `updated_at` требуется потому, что воркер истёкших публикаций задаёт его явно; само изменение timestamp триггером `set_updated_at` отдельного права не требует. `post_access`: `SELECT/INSERT/DELETE` для правил доступа и `UPDATE (subscription_type_id)` при замене уровня; `post_access_stage`: `SELECT/INSERT/DELETE` для расписания; `post_like`: `SELECT/INSERT/DELETE` для лайков; `post_block`: `SELECT/INSERT/DELETE` для связи постов с вложениями; `media`: `SELECT/INSERT/DELETE` для загрузки, проверки и удаления вложений; `notification`: `INSERT` при лайке; `author`: `SELECT` для проверки профиля и категории. Триггер `update_post_likes_count` меняет `post.likes_count` с правами вызывающей роли, поэтому этому столбцу нужен `UPDATE`. |
| `monetization_app` | `payment_order`: `SELECT/INSERT`, `UPDATE (status, paid_at, credited_attempt_id, canceled_at)` для создания, чтения и смены состояния заказа; `payment_attempt`: `SELECT/INSERT`, `UPDATE (status, external_transaction_id, charged_amount_minor, charged_currency, failure_reason, completed_at)` для обработки попыток оплаты; `donation` и `refund`: `SELECT/INSERT` для истории донатов и возвратов; `subscription_type`: `SELECT/INSERT`, `UPDATE (name, description, retired_at)` для управления уровнями; `billing_plan`: `SELECT/INSERT`, `UPDATE (amount_minor)` для тарифов; `subscription`: `SELECT/INSERT`, `UPDATE (billing_plan_id, status, cancellation_requested_at, ended_at)` для покупки, обновления и отмены договора; `subscription_period`: `SELECT/INSERT`, `UPDATE (revoked_at)` для расчётных периодов; `subscription_period_with_end`, `post_access` и `post_access_stage`: `SELECT` для расчёта длительности периода и доступа к постам. Эти SELECT также нужны вызываемым триггерам проверки автора, плана и предмета заказа. |

Идентификаторы таблиц генерируются UUID-функциями; отдельные права на последовательности приложениям не нужны. Права на новые таблицы **не выдаются автоматически**. При добавлении таблицы миграцией обновите явные `GRANT` в `database/admin/roles.sql` и повторно выполните выдачу прав, например `docker compose run --rm db_grants`.

## Параметризация SQL и проверка входов

Все значения пользователя передаются в pgx отдельными аргументами (`$1`, `$2`, ...), а не встраиваются в SQL. pgx использует extended protocol и по умолчанию кэширует подготовленные выражения на соединении. Исключение для сборки SQL — `getUser` в identity: имя колонки выбирается `switch` только из внутренних констант. `util.EscapeLike` экранирует `%`, `_` и `\` для ожидаемого поведения поиска; от SQL-инъекций защищает именно параметризация.

Поиск авторов и лента используют статические SQL-выражения с фиксированными номерами параметров и необязательными фильтрами `($n IS NULL OR ...)`.

Login ограничен 254 байтами; строка поиска — максимум 64 символа Unicode (для непустого поиска минимум 2). Пустой поисковый фильтр ленты допустим. Строки с `U+0000` отклоняются валидацией до SQL-запроса (HTTP 400; для gRPC username — `InvalidArgument`).

Примеры публичного поиска с обычной строкой и значениями, которые должны оставаться только данными:

```sh
curl --get 'http://localhost:8081/authors' --data-urlencode "q=O'Brien"
curl --get 'http://localhost:8081/authors' --data-urlencode "q=' OR '1'='1"
curl --get 'http://localhost:8082/feed' --data-urlencode 'sort=new' --data-urlencode "q='; DROP TABLE post; --"
```

Для входа, изменения nickname и создания поста используются запросы с CSRF-аутентификацией; соответствующие проверки параметризации и отказа на `U+0000` запускаются без сетевого сервера:

```sh
go test ./internal/identity/delivery/http -run 'TestAuthHandler_LoginSyntaxIsPassedAsValue|TestUpdateMyProfile_NicknameSyntaxIsPassedAsValue'
go test ./internal/content/delivery/http -run 'TestFeedFilters_SearchSyntaxIsPassedAsValue|TestPostHandler_NewPost_TitleInjectionIsValue|TestFeedFilters_Invalid'
go test ./internal/identity/dto ./internal/content/repository ./internal/identity/repository ./internal/pkg/validator
```

`O'Brien`, `' OR '1'='1` и `'; DROP TABLE post; --` ожидаются как обычные значения либо отклоняются валидацией. Проверяйте, что таблица `post` остаётся доступной после запросов. Изменения поисковых условий также не должны раскрывать `search_text` закрытых постов; пустой список доступных tiers означает отсутствие доступа к закрытым постам для анонимного пользователя.

Административная сессия через контейнер:

```sh
docker compose exec db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"
```

Для этой команды экспортируйте значения из локального `.env` в текущую оболочку; не передавайте пароль в отчётах или коммитах.

Проверка фактической роли приложения и намеренного отказа в ненужном доступе (для shell-команд экспортируйте `CONTENT_APP_PASSWORD` и `POSTGRES_DB`):

```sh
docker compose exec -e PGPASSWORD="$CONTENT_APP_PASSWORD" db \
  psql -h db -U content_app -d "$POSTGRES_DB" -c 'SELECT current_user;'
docker compose exec -e PGPASSWORD="$CONTENT_APP_PASSWORD" db \
  psql -h db -U content_app -d "$POSTGRES_DB" \
  -c 'SELECT password_hash FROM "user" LIMIT 1;'
```

Первая команда должна показать `content_app`; вторая должна завершиться ошибкой `permission denied`.

## Проверки приложения

Основные проверки Go-кода:

```sh
go build ./...
go vet ./...
go test ./...
```

Проверки текущей роли и атрибутов PostgreSQL выполняются в соединении сервиса через `current_user`; сведения о подключениях можно сопоставить по `application_name` и `usename` в `pg_stat_activity`. У каждой сервисной роли не должно быть членства в других ролях; `content_app` не должен читать `password_hash` из `"user"`.

## Пул соединений и сеть PostgreSQL

Каждый сервис создаёт один пул на процесс: `identity`, `content` и `monetization` ограничены 10 соединениями каждый; `backfill-search-text` — двумя. `application_name` в `pg_stat_activity` задан как `identity`, `content`, `monetization` и `post-search-backfill`.

Обычные HTTP-маршруты получают deadline 3 секунды (`request_timeout`), загрузка аватара/вложений и отдача вложений — 5 минут (`file_transfer_timeout`). Каждый отдельный запрос/пакет к БД в фоновых воркерах ограничен 3 секундами (`iteration_timeout`); полный проход может занять больше, если состоит из нескольких операций или пакетов. Внутренние gRPC-клиенты используют настроенный deadline 1 секунда; сервер передаёт контекст до запросов к БД и возвращает `DeadlineExceeded` при его истечении. Истечение ожидания пула в HTTP возвращается как 503. PostgreSQL `statement_timeout` и `lock_timeout` этим не задаются.

Настройки PostgreSQL лежат в `deployments/postgres/`: `postgresql.conf` подключает штатный конфиг из `PGDATA` и `conf.d/`, `conf.d/app.conf` задаёт `max_connections = 60`, `listen_addresses = '*'` и SCRAM-хэширование новых паролей, а Compose передаёт отдельный `pg_hba.conf`. Лимит 60 покрывает расчётную потребность 45 соединений (30 сервисных, 2 backfill, 2 миграции/grants, 3 мониторинга, 5 администрирования и 3 резервных) с запасом ещё 15.

`listen_addresses = '*'` нужен, чтобы PostgreSQL слушал интерфейс Compose-сети, а не только loopback внутри контейнера. Порт 5432 не опубликован на интерфейсе хоста, поэтому обычное подключение через `localhost:5432` недоступно. На некоторых Linux-хостах может оставаться прямой маршрут к IP контейнера через Docker bridge; такие TCP-подключения всё равно проверяются по подсети в `pg_hba.conf` и требуют SCRAM-аутентификацию для одной из разрешённых ролей. `trust` оставлен только для Unix-сокета роли `patreon` внутри контейнера БД; сетевых правил `trust` нет. Если меняете `POSTGRES_USER`, согласованно поменяйте имя администратора в `deployments/postgres/pg_hba.conf`.

Для существующего `pgdata` удалять том не требуется: конфигурационные файлы подключены как bind mounts и читаются при старте PostgreSQL. После изменения Compose-сети и конфигурации остановите и пересоздайте контейнеры, сохранив том:

```sh
docker compose down
docker compose up -d --build
```

Команда `docker compose down` без `-v` удаляет контейнеры и сеть, но сохраняет именованные тома, включая `pgdata`.

Для проверки подключайтесь из контейнера; порт 5432 на хосте недоступен:

```sh
docker compose exec db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'SHOW max_connections; SHOW listen_addresses;'
docker compose exec db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT name, sourcefile, pending_restart FROM pg_settings WHERE name IN ('max_connections', 'listen_addresses');"
docker compose exec db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'SELECT line_number, error FROM pg_hba_file_rules WHERE error IS NOT NULL;'
docker compose exec db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT application_name, usename, count(*) FROM pg_stat_activity WHERE usename IN ('identity_app', 'content_app', 'monetization_app') GROUP BY application_name, usename;"
```

Ожидается `max_connections = 60`, `listen_addresses = *`, `pending_restart = false` после перезапуска, пустой результат проверки `pg_hba_file_rules` и не более 10 подключений на сервис. Backfill можно отдельно сопоставить по `application_name = 'post-search-backfill'`; его максимум — 2.

### Параллельная нагрузка и исчерпание пула

Запускайте проверки только на тестовой БД. Для наблюдения за количеством подключений откройте `psql` в отдельном терминале и выполните запрос с `\watch`:

```sh
docker compose exec db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"
```

```sql
SELECT application_name, usename, count(*) AS connections
FROM pg_stat_activity
WHERE application_name IN ('identity', 'content', 'monetization', 'post-search-backfill')
GROUP BY application_name, usename
ORDER BY application_name;
\watch 1
```

Параллельные GET-запросы к трём сервисам не меняют данные. Для monetization нужен хотя бы один автор; скрипт получает его UUID из тестовой БД:

```sh
AUTHOR_ID="$(docker compose exec -T db psql -At -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'SELECT id FROM author ORDER BY id LIMIT 1')"
export AUTHOR_ID
seq 1 100 | xargs -P 30 -I{} sh -c '
  curl -sS -o /dev/null -w "identity %{http_code}\n" "http://localhost:8081/authors?q=test" &
  curl -sS -o /dev/null -w "content %{http_code}\n" "http://localhost:8082/feed?sort=new" &
  curl -sS -o /dev/null -w "monetization %{http_code}\n" "http://localhost:8083/authors/$AUTHOR_ID/subscription-options" &
  wait
'
```

Во время нагрузки число подключений каждого сервиса должно оставаться не выше 10. Для отдельной демонстрации ожидания пула удерживайте блокировку таблицы `post` в первом терминале:

```sh
docker compose exec -T db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
  -c 'BEGIN; LOCK TABLE post IN ACCESS EXCLUSIVE MODE; SELECT pg_sleep(15); COMMIT;'
```

Пока команда удерживает блокировку, во втором терминале отправьте 11 запросов ленты одновременно:

```sh
seq 1 11 | xargs -P 11 -I{} curl --max-time 6 -sS -o /dev/null -w '%{http_code}\n' \
  'http://localhost:8082/feed?sort=new'
```

При `max_conns = 10` часть запросов должна дождаться свободного соединения, а истечение HTTP deadline должно дать `503`. Блокировка автоматически освободится по завершении 15-секундной транзакции; не запускайте эту проверку на рабочей БД.

Неверный пароль для сетевого SCRAM-подключения должен быть отклонён:

```sh
docker compose exec -e PGPASSWORD=definitely-wrong db \
  psql -h db -U content_app -d "$POSTGRES_DB" -c 'SELECT 1;'
```

[Репозиторий фронтэнда](https://github.com/frontend-park-mail-ru/2026_2_Usage_limit_reached)

### Участники команды
 1. [Жуков Константин](https://github.com/ZhkvK)
 2. [Александр Конторжевский](https://github.com/KorneplodVictor)
 3. [Фёдор Семёнов](https://github.com/7drezz)
 4. [Даниил Паронько](https://github.com/Juuwe)

### Наши менторы
1. Frontend -- [Станислав Кригер](https://github.com/MoyStasik)
2. Go -- [Илья Денисенко](https://github.com/MatiXxD)
3. СУБД -- [Михаил Христокьян](https://github.com/MX126)
4. UX -- [Анастасия Слабодкина](https://t.me/heytall)

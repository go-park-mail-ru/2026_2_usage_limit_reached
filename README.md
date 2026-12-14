# 2026_2_usage_limit_reached
Бэкэнд-репозиторий проекта Patreon команды Usage limit reached

[Репозиторий фронтэнда](https://github.com/frontend-park-mail-ru/2026_2_Usage_limit_reached)

### Запуск через Makefile

Нужны Docker с Compose v2+ и GNU Make. Go на хосте для запуска контейнеров не нужен.
Команды выполняются из корня репозитория.

Перед первым запуском скопируйте `.env.example` в `.env` и заполните настройки.
Ключи S3 должны совпадать с `configs/s3.json`.

```bash
cp .env.example .env
make config
make up-demo
```

`make up-demo` собирает образы, ждёт готовности PostgreSQL, применяет миграции
схемы, загружает SQL-демоданные и аватарки в SeaweedFS, пересчитывает поисковый
текст постов и запускает сервисы вместе с мониторингом. Ошибка на любом этапе
останавливает следующие этапы. Запуск завершается после старта контейнеров;
проверки готовности HTTP API будут добавлены на этапе CI/CD.

Для запуска без загрузки демоданных используйте `make up`. Уже загруженные
данные при этом сохраняются. Оба варианта повторно применяют новые миграции
при каждом запуске и сохраняют существующие Docker volumes.

| Команда | Назначение |
| --- | --- |
| `make` / `make help` | Список команд |
| `make build` | Собрать образы приложений |
| `make lint` | Запустить установленный `golangci-lint` |
| `make test` | Запустить все Go-тесты |
| `make test-total` | Итоговое покрытие без моков и сгенерированных `.pb.go` файлов |
| `make check` | Линтер, тесты и проверка сборки Go-приложений |
| `make migrate` | Запустить БД и применить миграции схемы |
| `make seed` | Применить миграции, загрузить SQL-демоданные и аватарки |
| `make seed-data` | Применить миграции и загрузить только SQL-демоданные |
| `make seed-avatars` | Запустить SeaweedFS и загрузить аватарки |
| `make logs SERVICES="identity content"` | Смотреть логи выбранных сервисов |
| `make ps` | Статус всех контейнеров, включая завершившиеся |
| `make stop` | Остановить контейнеры |
| `make down` | Удалить контейнеры и сеть, сохранить данные |

Подробности загрузки данных и ограничения старых тестовых БД — в [seed/README.md](seed/README.md).
Порядок дальнейшего подключения CI/CD — в [docs/ci-cd-plan.md](docs/ci-cd-plan.md).
Пошаговая настройка GitHub, SSH и автоматической выкладки — в [docs/github-actions-setup.md](docs/github-actions-setup.md).

Для проверок нужны Go и установленный `golangci-lint` (в `PATH` или `$(go env GOPATH)/bin`).
`make test-total` выполняет все тесты и печатает только строку `total`;
при ошибке выводит лог тестов. Полный профиль сохраняется в `coverage.out`,
отфильтрованный — в `coverage_filtered.out`. Исключаются пути с `/mock_`
и файлы `.pb.go`, включая `_grpc.pb.go`. Рабочий mock-провайдер платежей
в `internal/pkg/payment_provider/mock/` остаётся в покрытии.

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

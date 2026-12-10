# Подключается из основного Makefile.
.PHONY: seed seed-avatars

seed: ## Запустить dev-окружение, применить seed и загрузить его аватарки
	docker compose up -d db seaweedfs
	docker compose run --rm db_migrate
	docker compose run --no-deps --rm db_grants
	docker compose -f docker-compose.yaml -f seed/docker-compose.seed-avatars.yml run --rm seed-avatars
	docker compose exec -T db sh -c 'exec psql --no-psqlrc --set ON_ERROR_STOP=1 --single-transaction --username="$$POSTGRES_USER" --dbname="$$POSTGRES_DB"' < seed/migrations/NNNNNN_seed_dev_data.up.sql
	docker compose --profile backfill run --build --no-deps --rm post-search-backfill

seed-avatars: ## Загрузить аватарки seed-пользователей в S3 (идемпотентно)
	docker compose -f docker-compose.yaml -f seed/docker-compose.seed-avatars.yml run --rm seed-avatars

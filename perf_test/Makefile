.DEFAULT_GOAL := help

BENCH = cd .. && go run ./perf_test/cmd/benchmark

# Передаём только явно заданные параметры; значения по умолчанию в config.yaml.
ARGS = $(if $(CONFIG),--config "$(CONFIG)") \
	$(if $(AUTHORS),--authors "$(AUTHORS)") \
	$(if $(POSTS),--posts "$(POSTS)") \
	$(if $(SEED),--seed "$(SEED)") \
	$(if $(RATE),--rate "$(RATE)") \
	$(if $(SECONDS),--seconds "$(SECONDS)") \
	$(if $(MAX_WORKERS),--max-workers "$(MAX_WORKERS)") \
	$(if $(SETTLE),--settle "$(SETTLE)") \
	$(if $(MODE),--mode "$(MODE)") \
	$(if $(filter undefined,$(origin WRITE_PROFILE)),,--write-profile "$(WRITE_PROFILE)") \
	$(if $(filter undefined,$(origin READ_PROFILE)),,--read-profile "$(READ_PROFILE)") \
	$(if $(SCENARIO),--scenario "$(SCENARIO)") \
	$(if $(PROFILE),--profile "$(PROFILE)") \
	$(if $(OFFSET),--offset "$(OFFSET)") \
	$(if $(TARGETS),--targets "$(TARGETS)") \
	$(if $(VEGETA),--vegeta "$(VEGETA)") \
	$(if $(BASELINE),--baseline "$(BASELINE)") \
	$(if $(CANDIDATE),--candidate "$(CANDIDATE)") \
	$(if $(ALLOW_PG_SETTINGS),--allow-pg-settings "$(ALLOW_PG_SETTINGS)") \
	$(if $(CONFIRM),--confirm "$(CONFIRM)") \
	$(if $(filter 1,$(RESET)),--reset-existing) \
	$(if $(filter 1,$(KEEP_RUNNING)),--keep-running)

COMMANDS := tools config prepare ps stop generate test-generators test-integration start write read reset benchmark doctor compare test-benchmark

.PHONY: help $(COMMANDS) report test-report

help:
	@printf '%s\n' \
	  'make doctor     Проверить окружение' \
	  'make tools      Подготовить Vegeta' \
	  'make benchmark  Запустить весь эксперимент' \
	  'make start      Запустить стенд' \
	  'make prepare    Поднять БД и применить миграции' \
	  'make generate   Подготовить авторов и targets' \
	  'make write      Нагрузить создание постов' \
	  'make read       Нагрузить ленту или поиск' \
	  'make compare    Сопоставить два прогона' \
	  'make report     Построить отчёт из RUN (опционально OUT)' \
	  'make reset      Удалить тестовые тома (CONFIRM=ulr-perf)' \
	  'make stop       Остановить тестовые контейнеры' \
	  'make config     Проверить Compose' \
	  'make ps         Показать тестовые контейнеры' \
	  'make test-generators / test-integration / test-benchmark / test-report'

$(COMMANDS):
	@$(BENCH) $@ $(ARGS)

report:
	@cd .. && go run ./perf_test/cmd/report -run "$(RUN)" -out "$(OUT)"

test-report:
	@cd .. && go test -count=1 ./perf_test/cmd/report

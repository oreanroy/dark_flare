.PHONY: start rebuild watch

ifneq ($(filter watch,$(MAKECMDGOALS)),)
start: watch
	@:

watch:
	./scripts/start-watch.sh
else ifneq ($(filter rebuild,$(MAKECMDGOALS)),)
start: rebuild
	@:

rebuild:
	./scripts/start-rebuild.sh
else
start:
	./scripts/start.sh

rebuild:
	./scripts/start-rebuild.sh

watch:
	./scripts/start-watch.sh
endif

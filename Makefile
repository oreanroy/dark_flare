.PHONY: start rebuild

ifeq ($(filter rebuild,$(MAKECMDGOALS)),rebuild)
start: rebuild
	@:

rebuild:
	./scripts/start-rebuild.sh
else
start:
	./scripts/start.sh
endif

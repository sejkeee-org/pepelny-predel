# Пепельный предел

Нативный сетевой прототип low-poly королевской битвы: 16 игроков, 8 дуэтов, четыре стартовых класса, восемь заклинаний и сжимающийся туман. `game-client` — Godot 4.7.2; `game-control` обслуживает HTTP и поиск матча; `game-server` считает бой и обслуживает UDP. Оба сервера написаны на Go 1.27. Состав, статус, контрольные снимки и результат матча хранятся в PostgreSQL `dungeon-master`. Релизы клиента доступны на странице Releases репозитория.

## Локальный запуск

Нужны соседний `../../dot-yes-framework`, запущенные `negotiation` и `dungeon-master` с их PostgreSQL, Go 1.27 и Godot 4.7.2. В `dungeon-master` примените миграции до `0004_game_matches.sql` перед запуском. Затем:

```sh
INTERNAL_TOKEN=local-dev-token HTTP_ADDR=:8092 DUNGEON_MASTER_URL=http://localhost:8082 go run ./game-server/cmd/pepelny-predel
```

В другом терминале:

```sh
INTERNAL_TOKEN=local-dev-token HTTP_ADDR=:8090 GAME_SERVER_URL=http://localhost:8092 NEGOTIATION_URL=http://localhost:8081 DUNGEON_MASTER_URL=http://localhost:8082 go run ./game-control
```

Откройте `game-client/project.godot` в Godot. Для локального сервера передайте аргумент проекта `--server=http://127.0.0.1:8090`. Создайте аккаунт в клиенте, войдите и выберите класс. Поиск начинается через dungeon-master. Матч открывается после входа 16 игроков.

В лобби есть 20 секунд на выбор высадки: `7` — крепость, `8` — лес, `9` — лагерь, `0` — руины. Если напарники выбрали разные районы, действует выбор лидера (первого слота). Сервер разводит дуэты по площадкам и даёт три секунды до начала боя.

## Сеть

HTTP-компонент проверяет вход, ищет матч через Dungeon Master и выдаёт билет. Game-server принимает назначение через защищённый внутренний API. Все игровые вводы идут по UDP (30 пакетов/с), сервер считает 30 тиков/с и отправляет бинарный снимок раз в три тика. Размер снимка не превышает 512 байт. Билет привязывает UDP-пакет к сессии. Клиент предсказывает локальное перемещение и сглаживает остальные объекты. В кластере HTTP доступен через `/api/v1/pepelny-predel` на `games.sejkeee.tech`; UDP использует порт 30091 на том же адресе.

Сервер сохраняет состояние в `dungeon-master` при создании матча, каждые 5 секунд и при завершении. Записи идут асинхронно и не задерживают UDP-тик. После перезапуска сервер восстанавливает активные матчи из PostgreSQL, а клиент автоматически получает новый UDP-билет. При аварийном завершении возможна потеря прогресса последних 5 секунд.

Пакет ввода: тип `1`, 16-байтовый билет, порядковый номер, оси движения, угол, биты действий, цель. Снимок: тип `2`, тик, подтверждённый номер, слот, победитель, радиус тумана, своё снаряжение, 16 бойцов, до 16 ближайших предметов, ледяные стены, огненные зоны и метка дуэта. Числа little-endian. Сервер отвергает старые порядковые номера, проверяет ману, откат и дальность размещения. Для проверки UDP-маршрута посылайте `PPING001`; сервер отвечает `PPONG001`.

## Конфигурация

Типизированная `.run/config.yaml` задаёт `http_addr`, `udp_addr`, `game_name`, `auth_service`, `matchmaking_service`, `negotiation_url`, `dungeon_master_url`, `discovery_ttl`. Адрес Citadel берётся из `CITADEL_INSTANCES`. `INTERNAL_TOKEN` обязателен и читается из Kubernetes Secret `dungeon-master-secrets`. `PUBLIC_UDP_PORT` задаёт порт, сообщаемый клиенту. Для локального запуска это 8091, в кластере — 30091.

## Сборка и проверка

```sh
make test
make build
docker build --build-context dot-yes-framework=../../dot-yes-framework -f game-server/Dockerfile -t sejkeee/pepelny-predel:local .
docker build --build-context dot-yes-framework=../../dot-yes-framework -f game-control/Dockerfile -t sejkeee/pepelny-predel-control:local .
```

Для нативных архивов установите официальные export templates Godot 4.7.2, затем выполните `godot --headless --path game-client --export-release Linux`, `Windows Desktop` и `macOS`. Workflow публикует game-server и game-control при push в `master`; клиентские релизы собираются отдельно.

В Kubernetes сначала примените `k8s/deployment.yaml`, дождитесь `deployment/pepelny-predel-match`, затем примените `k8s/match-services.yaml`. После этого примените `k8s/control.yaml`, дождитесь `deployment/pepelny-predel-control` и примените `k8s/control-service.yaml`. Workflow делает эти шаги по порядку. HTTP-API живёт на worker, UDP-матч — на game-узле. `workflow_dispatch` позволяет обновить `game-control` или `game-server` отдельно; клиент экспортируется отдельным workflow.

## Границы прототипа

Матч использует открытую тестовую геометрию четырёх районов. Ещё не реализована сложная проходимость укрытий. Для публичного плейтеста эту возможность нужно завершить.

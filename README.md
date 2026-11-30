# Пепельный предел

Нативный сетевой прототип low-poly королевской битвы: 16 игроков, 8 дуэтов, четыре стартовых класса, восемь заклинаний и сжимающийся туман. `game-client` — Godot 4.7.2; `game-control` обслуживает HTTP и поиск матча; `game-server` считает бой и обслуживает UDP. Оба сервера написаны на Go 1.27. Состав, статус, контрольные снимки и результат матча хранятся в PostgreSQL `dungeon-master`. Релизы клиента доступны на странице Releases репозитория.

## Локальный запуск

Нужны соседний `../../dot-yes-framework`, запущенные `negotiation` и `dungeon-master` с их PostgreSQL, Go 1.27 и Godot 4.7.2. В `dungeon-master` примените миграции до `0005_match_servers.sql` перед запуском. Затем:

```sh
INTERNAL_TOKEN=local-dev-token HTTP_ADDR=:8092 DUNGEON_MASTER_URL=http://localhost:8082 go run ./game-server/cmd/pepelny-predel
```

В другом терминале:

```sh
INTERNAL_TOKEN=local-dev-token HTTP_ADDR=:8090 GAME_SERVER_URL=http://localhost:8092 NEGOTIATION_URL=http://localhost:8081 DUNGEON_MASTER_URL=http://localhost:8082 go run ./game-control
```

Откройте `game-client/project.godot` в Godot. Для локального сервера передайте аргумент проекта `--server=http://127.0.0.1:8090`. Создайте аккаунт в клиенте, войдите и выберите класс. Кнопка «Войти и найти матч» ищет 16 игроков через Dungeon Master. Кнопка «Бой с ботами» сразу создаёт полноценный матч: вы, бот-напарник и 14 соперников. Для обоих режимов нужны работающие Dungeon Master и игровой сервер.

Боты считаются на закреплённом сервере матча. Они передвигаются, собирают добычу, применяют способности, атакуют и поднимают напарников через общие правила боя; состав, тики и результат записываются в Dungeon Master. Боты не требуют аккаунтов Negotiation и не занимают места в очереди PvP.

В лобби есть 20 секунд на выбор высадки: `7` — крепость, `8` — лес, `9` — лагерь, `0` — руины. Если напарники выбрали разные районы, действует выбор лидера (первого слота). Сервер разводит дуэты по площадкам и даёт три секунды до начала боя.

## Сеть

HTTP-компонент проверяет вход и ищет матч через Dungeon Master. При формировании группы Dungeon Master назначает одну игровую реплику. API получает её внутренний HTTP-адрес и отдаёт клиенту `udp_host`, `udp_port` и билет. Весь игровой ввод идёт напрямую на назначенный узел по UDP (30 пакетов/с); сервер считает 30 тиков/с и отправляет бинарный снимок раз в три тика. Размер снимка не превышает 512 байт. Клиент предсказывает локальное перемещение и сглаживает остальные объекты. В кластере HTTP доступен через `/api/v1/pepelny-predel` на `games.sejkeee.tech`, а UDP — на IP игрового узла и порту 30091.

Состав, владелец и результат матча хранятся в PostgreSQL `dungeon-master`. Реплика обновляет heartbeat каждые 5 секунд. Если она пропала, её матчи становятся `abandoned`; клиент возвращается к поиску нового матча. Активный бой на другой реплике не восстанавливается.

Пакет ввода: тип `1`, 16-байтовый билет, порядковый номер, оси движения, угол, биты действий, цель. Снимок: тип `2`, тик, подтверждённый номер, слот, победитель, радиус тумана, своё снаряжение, 16 бойцов, до 16 ближайших предметов, ледяные стены, огненные зоны и метка дуэта. Числа little-endian. Сервер отвергает старые порядковые номера, проверяет ману, откат и дальность размещения. Для проверки UDP-маршрута посылайте `PPING001`; сервер отвечает `PPONG001`.

## Конфигурация

Типизированная `.run/config.yaml` задаёт `http_addr`, `udp_addr`, `game_name`, `auth_service`, `matchmaking_service`, `negotiation_url`, `dungeon_master_url`, `discovery_ttl`. Адрес Citadel берётся из `CITADEL_INSTANCES`. `INTERNAL_TOKEN` обязателен и читается из Kubernetes Secret `dungeon-master-secrets`. `PUBLIC_UDP_HOST` или `NODE_IP` задаёт публичный адрес игрового узла; `PUBLIC_UDP_PORT` — порт. Для локального запуска это 127.0.0.1:8091, в кластере — IP узла:30091.

## Сборка и проверка

```sh
make test
make build
docker build --build-context dot-yes-framework=../../dot-yes-framework -f game-server/Dockerfile -t sejkeee/pepelny-predel:local .
docker build --build-context dot-yes-framework=../../dot-yes-framework -f game-control/Dockerfile -t sejkeee/pepelny-predel-control:local .
```

Для нативных архивов установите официальные export templates Godot 4.7.2, затем выполните `godot --headless --path game-client --export-release Linux`, `Windows Desktop` и `macOS`. Workflow публикует game-server и game-control при push в `master`; клиентские релизы собираются отдельно.

В Kubernetes сначала примените `k8s/match-services.yaml`, затем `k8s/deployment.yaml` и дождитесь `deployment/pepelny-predel-match`. После этого примените `k8s/control.yaml` и `k8s/control-service.yaml`. Каждый игровой pod занимает UDP hostPort 30091 на отдельном узле с меткой `dot-yes/game=true`. Для двух реплик нужны два таких узла с доступным извне UDP-портом. Workflow делает шаги по порядку; `workflow_dispatch` позволяет обновить компоненты отдельно.

## Границы прототипа

Матч использует открытую тестовую геометрию четырёх районов. Ещё не реализована сложная проходимость укрытий. Для публичного плейтеста эту возможность нужно завершить.

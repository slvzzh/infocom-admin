# Лабораторная 1 - Настройка мониторинга маленького сервиса
## Цель

Сделать маленький простой сервис (сам или сгенерировать) и поднять для него полный мониторинг: метрики, логи и трейсы. Метрики и логи смотрим в Grafana, трейсы — отдельно в Jaeger. Это все три кита observability на одном своём сервисе.

## Часть 1 - Сервис с кнопками
### 1. Страница сервиса 
DeepSeek сгенерировал сервис на go с 3 кнопками. Вот как он выглядит:
![Страница сервиса](pictures/service.png)

### 2. Объявление метрик
В сервисе натроены метрики - кол-во запросов всего, кол-во ошибок и гистограмма: 
![](pictures/metrics.png)

### 3. Объявление структуры логов

В сервисе также настроены структурированные логи, которые функцией logJSON пишутся в Stdout:
![](pictures/logs.png)

### 4. Настройка OTEL

Настраиваем отправку спанов по gRPC на jaeger:4317 каждые 5 сек. (это не будет работать пока что, так как jaeger еще не поднят): 
![](pictures/OTel.png)

## Часть 2 - Метрики (Prometheus + Grafana)



Далее подключаем Prometheus для сбора метрик и графану. Для этого создаем файл prometheus.yml в папке /prometheus:
![](pictures/prom%20yml.png)

Добваляем путь к метрикам в metrics-path и устанавливаем интервал scrape'а метрик и evaluation-interval в 5 сек.

В docker-compose.yml добавляем настройки контейнеров prometheus и graphana:

![](pictures/docker-compose%20prometheus.png)

В настройках прометеуса мы биндим файл его настроек /etc/prometheus/prometheus.yml к файлу настроек в директории на хосте, а также база данных метрик будет храниться на хосте в prom-data volume (биндим к ней директорию /prometheus)

В Настройках графаны мы устанавливаем пароль и логин.

Далее запускаем compose:

![](pictures/compose%20with%20prometheus%20&%20graphana.png)

Проверим что все работает. Выводим запущенные конейнеры через compose ps:

![](pictures/ps%20containers.png)

Зайдем на порт 9090 чтобы проверить prometheus:

![](pictures/check%20prometheus.png)

Как видно, работает и метрики выдает

Далее зайдем на графану и подключим prometheus как datasource:

![](pictures/graphana%20source.png)

Строим график нагрузки:

![](pictures/rps.png)

Строим график доли ошибок:

![](pictures/errors.png)

Строим перцентиль времени ответа:

![](pictures/p95.png)

## Часть 3 - Логи (Loki + Promtail → Grafana)
Создадим файл /promtail/promtail-config.yaml:
![](pictures/promtail.png)
Записываем имя контейнера в метку контейнер, указываем url локи для пуша логов в него. Через docker.sock promtail получает информацию о контейнерах ,обновляет раз в 5 секунд.

В docker-compose.yml добавляем сервисы loki и promtail, не забывая забиндить конфиг promtail-config.yaml и docker-sock:
![](pictures/loki-promtail-compose.png)

Потом подключаем локи как источник данных в графану и ищем ошибки в графане: 
![](pictures/loki-logs-find.png)

## Часть 4 — Трейсы (OpenTelemetry → Jaeger)
Сначала настраиваем работу с трейсами в приложении: в обработчике задержки оборачиваем операцию во вложенный спан, а в обработчике ошибки помечаем спан ошибочным
![](pictures/trace.png)

Далее добавляем сервис Jaeger'a, устанавливая порты для приема трейсов и отдачи UI на 16686:
![](pictures/jaeger.png)

Проверим работу jaeger - нажимаем создать задержку и ищем ее в jaeger:
![](pictures/checkjaeger.png)

Создадим ошибку и проверим что спан с ошибкой появляется:
![](pictures/errorjaeger.png)

Далее идем в графану и там ищем какой-нибудь лог, берем из него trace_id и ищем по trace_id в jaeger:
![](pictures/log-with-trace.png)
И проверяем наличие в jaeger:
![](pictures/bytrace.png)
## Часть 5 — Трейсы (OpenTelemetry → Jaeger)



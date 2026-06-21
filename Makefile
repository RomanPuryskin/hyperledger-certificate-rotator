# Makefile
.PHONY: build test run docker-build docker-load deploy undeploy logs metrics cert-info help

CLUSTER_NAME ?= fabric-lab
IMG ?= fabric-cert-operator:latest
NAMESPACE ?= fabric-system

help: ## Показать список команд
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# ── Разработка ──────────────────────────────────────────
tidy: ## go mod tidy
	go mod tidy

build: ## Собрать бинарь локально
	go build -o bin/manager ./

test: ## Запустить тесты
	go test ./... -v

run: ## Запустить оператор локально (нужен kubeconfig)
	go run ./main.go \
		--metrics-bind-address=:8080 \
		--health-probe-bind-address=:8081 \
		--leader-elect=false

# ── Docker ───────────────────────────────────────────────
docker-build: ## Собрать Docker образ
	docker build -t $(IMG) .

docker-load: docker-build ## Загрузить образ в Kind кластер
	kind load docker-image $(IMG) --name $(CLUSTER_NAME)

# ── Kubernetes ───────────────────────────────────────────
install-crd: ## Установить CRD
	kubectl apply -f config/crd/certificaterotation.yaml

uninstall-crd: ## Удалить CRD
	kubectl delete -f config/crd/certificaterotation.yaml

deploy: docker-load ## Полный deploy (сборка + загрузка + apply)
	kubectl apply -f config/rbac/role.yaml
	kubectl apply -f config/manager/manager.yaml
	kubectl rollout restart deployment/fabric-cert-operator -n $(NAMESPACE)

undeploy: ## Удалить оператор из кластера
	kubectl delete -f config/manager/manager.yaml --ignore-not-found
	kubectl delete -f config/rbac/role.yaml --ignore-not-found

apply-sample: ## Применить тестовый CR
	kubectl apply -f config/samples/peer-rotation.yaml

delete-sample: ## Удалить тестовый CR
	kubectl delete -f config/samples/peer-rotation.yaml --ignore-not-found

# ── Отладка ──────────────────────────────────────────────
logs: ## Следить за логами оператора
	kubectl logs -f deploy/fabric-cert-operator -n $(NAMESPACE)

status: ## Показать статус CertificateRotation ресурсов
	kubectl get certificaterotations -n $(NAMESPACE) -o wide

metrics: ## Port-forward метрик и показать fabric_cert метрики
	@echo "Opening metrics on http://localhost:8080/metrics"
	@echo "Press Ctrl+C to stop"
	kubectl port-forward -n $(NAMESPACE) deploy/fabric-cert-operator 8080:8080 &
	sleep 2
	curl -s http://localhost:8080/metrics | grep fabric_cert || true
	@kill $$(lsof -t -i:8080) 2>/dev/null || true

cert-info: ## Показать информацию о сертификате в Secret
	@echo "Certificate in peer-tls secret:"
	kubectl get secret peer-tls -n $(NAMESPACE) \
		-o jsonpath='{.data.tls\.crt}' | base64 -d | openssl x509 -noout -dates -subject

watch: ## Следить за изменениями CertificateRotation
	watch -n 5 "kubectl get certificaterotations -n $(NAMESPACE) && echo '' && kubectl get pods -n $(NAMESPACE)"

# ── Cluster ──────────────────────────────────────────────
cluster-create: ## Создать Kind кластер
	kind create cluster --name $(CLUSTER_NAME)

cluster-delete: ## Удалить Kind кластер
	kind delete cluster --name $(CLUSTER_NAME)

# ── Full Setup ───────────────────────────────────────────
setup: ## Полный первоначальный setup (из чистого состояния)
	bash hack/setup-local.sh

#!/usr/bin/env bash
# hack/setup-local.sh
# Полный скрипт разворачивания проекта на локальной машине
# Запускать: bash hack/setup-local.sh

set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

log()  { echo -e "${GREEN}[✓]${NC} $*"; }
info() { echo -e "${BLUE}[→]${NC} $*"; }
warn() { echo -e "${YELLOW}[!]${NC} $*"; }
fail() { echo -e "${RED}[✗]${NC} $*"; exit 1; }

# ──────────────────────────────────────────────
# 1. Проверка зависимостей
# ──────────────────────────────────────────────
info "Checking dependencies..."

command -v go       &>/dev/null || fail "Go not found. Install from https://golang.org"
command -v docker   &>/dev/null || fail "Docker not found. Install from https://docker.com"
command -v kubectl  &>/dev/null || fail "kubectl not found. Install from https://kubernetes.io/docs/tasks/tools"
command -v kind     &>/dev/null || fail "kind not found. Run: go install sigs.k8s.io/kind@latest"

log "All dependencies found"
go version
docker version --format 'Docker {{.Server.Version}}'

# ──────────────────────────────────────────────
# 2. Создать Kind кластер
# ──────────────────────────────────────────────
info "Creating Kind cluster..."

if kind get clusters | grep -q "fabric-lab"; then
    warn "Cluster 'fabric-lab' already exists, skipping creation"
else
    kind create cluster --name fabric-lab
    log "Cluster created"
fi

kubectl cluster-info --context kind-fabric-lab
log "kubectl connected to cluster"

# ──────────────────────────────────────────────
# 3. Создать namespace
# ──────────────────────────────────────────────
info "Creating namespace fabric-system..."
kubectl create namespace fabric-system --dry-run=client -o yaml | kubectl apply -f -
log "Namespace ready"

# ──────────────────────────────────────────────
# 4. Установить CRD
# ──────────────────────────────────────────────
info "Applying CRD..."
kubectl apply -f config/crd/certificaterotation.yaml
log "CRD installed"

# ──────────────────────────────────────────────
# 5. Применить RBAC
# ──────────────────────────────────────────────
info "Applying RBAC..."
kubectl apply -f config/rbac/role.yaml
log "RBAC applied"

# ──────────────────────────────────────────────
# 6. Запустить Fabric CA
# ──────────────────────────────────────────────
info "Deploying Fabric CA..."
kubectl apply -f config/manager/fabric-ca.yaml

info "Waiting for Fabric CA to be ready..."
kubectl wait --for=condition=available deployment/fabric-ca \
    -n fabric-system --timeout=120s
log "Fabric CA is running"

# Port-forward в фоне (для следующего шага — получения сертификата)
info "Port-forwarding Fabric CA to localhost:7054..."
kubectl port-forward -n fabric-system svc/fabric-ca 7054:7054 &
PF_PID=$!
sleep 3

# ──────────────────────────────────────────────
# 7. Получить начальный сертификат через curl
# ──────────────────────────────────────────────
info "Enrolling initial certificate from Fabric CA..."

# CSR для admin
CERT_DIR="$(mktemp -d)"
echo "Using temp dir: $CERT_DIR"

# Генерируем ключ
openssl genrsa -out "$CERT_DIR/key.pem" 2048 2>/dev/null

# Генерируем CSR
openssl req -new -key "$CERT_DIR/key.pem" \
    -out "$CERT_DIR/csr.pem" \
    -subj "/CN=admin/O=Hyperledger" 2>/dev/null

# Кодируем CSR в base64
CSR_B64=$(base64 -w0 < "$CERT_DIR/csr.pem")

# Enroll через HTTP API
ENROLL_RESP=$(curl -s -k \
    -u admin:adminpw \
    -X POST \
    -H "Content-Type: application/json" \
    -d "{\"certificate_request\":\"$CSR_B64\"}" \
    "http://localhost:7054/api/v1/enroll" 2>&1) || true

echo "Enroll response: $ENROLL_RESP" | head -c 200

# Если enroll не удался, создаём самоподписанный сертификат для теста
if echo "$ENROLL_RESP" | grep -q '"success":true'; then
    log "Got certificate from Fabric CA"
    CERT_B64=$(echo "$ENROLL_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['result']['Cert'])" 2>/dev/null || \
               echo "$ENROLL_RESP" | grep -o '"Cert":"[^"]*"' | cut -d'"' -f4)
    echo "$CERT_B64" | base64 -d > "$CERT_DIR/cert.pem"
else
    warn "Fabric CA enroll failed, generating self-signed cert for testing..."
    # Самоподписанный сертификат с коротким TTL (5 минут для демо)
    openssl req -new -x509 \
        -key "$CERT_DIR/key.pem" \
        -out "$CERT_DIR/cert.pem" \
        -days 0 \
        -subj "/CN=admin/O=Hyperledger" \
        -addext "notAfter=`date -d '+5 minutes' '+%Y%m%d%H%M%SZ' 2>/dev/null || date -v+5M '+%Y%m%d%H%M%SZ'`" \
        2>/dev/null || \
    openssl req -new -x509 \
        -key "$CERT_DIR/key.pem" \
        -out "$CERT_DIR/cert.pem" \
        -days 1 \
        -subj "/CN=admin/O=Hyperledger" 2>/dev/null
    log "Self-signed cert generated"
fi

# Проверяем сертификат
openssl x509 -in "$CERT_DIR/cert.pem" -noout -dates 2>/dev/null || true

# ──────────────────────────────────────────────
# 8. Создать Kubernetes Secret
# ──────────────────────────────────────────────
info "Creating peer-tls Secret..."
kubectl create secret generic peer-tls \
    --from-file=tls.crt="$CERT_DIR/cert.pem" \
    --from-file=tls.key="$CERT_DIR/key.pem" \
    -n fabric-system \
    --dry-run=client -o yaml | kubectl apply -f -
log "Secret peer-tls created"

# Останавливаем port-forward
kill $PF_PID 2>/dev/null || true

# ──────────────────────────────────────────────
# 9. Собрать оператор и загрузить в Kind
# ──────────────────────────────────────────────
info "Building operator Docker image..."
docker build -t fabric-cert-operator:latest .
log "Image built"

info "Loading image into Kind cluster..."
kind load docker-image fabric-cert-operator:latest --name fabric-lab
log "Image loaded into cluster"

# ──────────────────────────────────────────────
# 10. Запустить оператор
# ──────────────────────────────────────────────
info "Deploying operator..."
kubectl apply -f config/manager/manager.yaml

info "Waiting for operator to be ready..."
kubectl wait --for=condition=available deployment/fabric-cert-operator \
    -n fabric-system --timeout=60s
log "Operator is running"

# ──────────────────────────────────────────────
# 11. Применить тестовый CR и Peer
# ──────────────────────────────────────────────
info "Applying sample CertificateRotation and peer-nginx..."
kubectl apply -f config/samples/peer-rotation.yaml
log "Resources applied"

# ──────────────────────────────────────────────
# Готово!
# ──────────────────────────────────────────────
echo ""
echo -e "${GREEN}═══════════════════════════════════════════════${NC}"
echo -e "${GREEN}  Operator deployed successfully!${NC}"
echo -e "${GREEN}═══════════════════════════════════════════════${NC}"
echo ""
echo "Useful commands:"
echo ""
echo "  # Смотреть статус оператора"
echo "  kubectl get certificaterotations -n fabric-system"
echo ""
echo "  # Логи оператора"
echo "  kubectl logs -f deploy/fabric-cert-operator -n fabric-system"
echo ""
echo "  # Метрики Prometheus"
echo "  kubectl port-forward -n fabric-system deploy/fabric-cert-operator 8080:8080"
echo "  curl http://localhost:8080/metrics | grep fabric_cert"
echo ""
echo "  # Текущий сертификат в Secret"
echo "  kubectl get secret peer-tls -n fabric-system -o jsonpath='{.data.tls\\.crt}' | base64 -d | openssl x509 -noout -dates"
echo ""
echo "  # Очистить всё"
echo "  kind delete cluster --name fabric-lab"
echo ""

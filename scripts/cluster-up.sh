#!/usr/bin/env bash
set -euo pipefail

CLUSTER_NAME="${CLUSTER_NAME:-kugada-dev}"
GATEWAY_API_VERSION="${GATEWAY_API_VERSION:-v1.2.1}"
CILIUM_VERSION="${CILIUM_VERSION:-1.17.1}"

for bin in kind kubectl helm; do
  if ! command -v "$bin" >/dev/null 2>&1; then
    echo "ERROR: required tool '$bin' not found in PATH" >&2
    exit 1
  fi
done

if ! kind get clusters | grep -qx "$CLUSTER_NAME"; then
  echo "==> Creating kind cluster '$CLUSTER_NAME' (default CNI disabled for Cilium)..."
  kind create cluster --name "$CLUSTER_NAME" --config - <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
networking:
  disableDefaultCNI: true
  kubeProxyMode: none
nodes:
  - role: control-plane
    extraPortMappings:
      - containerPort: 30080
        hostPort: ${KUGADA_HOST_PORT:-18080}
        protocol: TCP
  - role: worker
  - role: worker
EOF
else
  echo "==> Reusing existing kind cluster '$CLUSTER_NAME'"
fi

kubectl config use-context "kind-${CLUSTER_NAME}"

echo "==> Installing Kubernetes Gateway API CRDs (${GATEWAY_API_VERSION}, experimental channel)..."
kubectl apply --server-side -f "https://github.com/kubernetes-sigs/gateway-api/releases/download/${GATEWAY_API_VERSION}/experimental-install.yaml"

echo "==> Detecting control-plane InternalIP for Cilium kubeProxyReplacement..."
CONTROL_PLANE_IP="$(kubectl get node "${CLUSTER_NAME}-control-plane" -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')"
echo "    Control-plane IP: ${CONTROL_PLANE_IP}"

echo "==> Installing Cilium ${CILIUM_VERSION} with Gateway API enabled..."
helm repo add cilium https://helm.cilium.io/ >/dev/null 2>&1 || true
helm repo update cilium >/dev/null
helm upgrade --install cilium cilium/cilium \
  --version "${CILIUM_VERSION}" \
  --namespace kube-system \
  --set kubeProxyReplacement=true \
  --set k8sServiceHost="${CONTROL_PLANE_IP}" \
  --set k8sServicePort=6443 \
  --set gatewayAPI.enabled=true \
  --set l2announcements.enabled=true \
  --set externalIPs.enabled=true \
  --set operator.replicas=1 \
  --wait --timeout=3m

echo "==> Waiting for GatewayClass 'cilium'..."
kubectl wait --for=condition=Accepted gatewayclass/cilium --timeout=120s || true

echo "==> Applying Kugada test fixtures..."
kubectl apply -f deploy/test-fixtures/

echo "==> Cluster '$CLUSTER_NAME' is ready! Run 'make dev' to start Kugada."

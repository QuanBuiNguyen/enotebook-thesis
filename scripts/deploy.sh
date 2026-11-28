#!/bin/bash
set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

REGISTRY="registry.example.com"
IMAGE_NAME="cohere-asr"
VERSION="v2.0.0"
NAMESPACE="default"

echo -e "${GREEN}=== Cohere ASR v2 Deployment ===${NC}"
echo ""

echo -e "${YELLOW}Step 1: Building Docker image...${NC}"
docker build -t ${IMAGE_NAME}:${VERSION} .
echo -e "${GREEN}Image built${NC}"

echo -e "${YELLOW}Step 2: Tagging image...${NC}"
docker tag ${IMAGE_NAME}:${VERSION} ${REGISTRY}/${IMAGE_NAME}:${VERSION}
docker tag ${IMAGE_NAME}:${VERSION} ${REGISTRY}/${IMAGE_NAME}:latest
echo -e "${GREEN}Image tagged${NC}"

echo -e "${YELLOW}Step 3: Pushing to registry...${NC}"
docker push ${REGISTRY}/${IMAGE_NAME}:${VERSION}
docker push ${REGISTRY}/${IMAGE_NAME}:latest
echo -e "${GREEN}Image pushed${NC}"

echo -e "${YELLOW}Step 4: Applying Kubernetes manifests...${NC}"
kubectl apply -f k8s/deployment-v2.yaml -n ${NAMESPACE}
echo -e "${GREEN}Manifests applied${NC}"

echo -e "${YELLOW}Step 5: Waiting for rollout...${NC}"
kubectl rollout status deployment/cohere-asr-v2 -n ${NAMESPACE} --timeout=5m
echo -e "${GREEN}Rollout complete${NC}"

echo -e "${YELLOW}Step 6: Verifying deployment...${NC}"
PODS=$(kubectl get pods -n ${NAMESPACE} -l app=cohere-asr,version=v2.0.0 -o jsonpath='{.items[*].metadata.name}')
for POD in ${PODS}; do
    kubectl wait --for=condition=ready pod/${POD} -n ${NAMESPACE} --timeout=2m
done
echo -e "${GREEN}All pods ready${NC}"

echo -e "${YELLOW}Step 7: Getting service endpoint...${NC}"
SERVICE_IP=$(kubectl get svc cohere-asr-v2 -n ${NAMESPACE} -o jsonpath='{.status.loadBalancer.ingress[0].ip}')
if [ -z "$SERVICE_IP" ]; then
    SERVICE_IP=$(kubectl get svc cohere-asr-v2 -n ${NAMESPACE} -o jsonpath='{.spec.clusterIP}')
fi
echo "Service IP: ${SERVICE_IP}"

echo -e "${YELLOW}Step 8: Health check...${NC}"
sleep 10
if curl -f -s http://${SERVICE_IP}:2001/health > /dev/null; then
    echo -e "${GREEN}Health check passed${NC}"
else
    echo -e "${RED}Health check failed${NC}"
    exit 1
fi

echo ""
echo -e "${GREEN}=== Deployment Complete ===${NC}"
echo "Service: http://${SERVICE_IP}:2001"
echo "Next: Enable 10% traffic when ready"
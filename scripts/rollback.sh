#!/bin/bash
set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

echo -e "${RED}=== EMERGENCY ROLLBACK ===${NC}"
echo ""

SERVICE_IP=$(kubectl get svc cohere-asr-v2 -o jsonpath='{.status.loadBalancer.ingress[0].ip}')
if [ -z "$SERVICE_IP" ]; then
    SERVICE_IP=$(kubectl get svc cohere-asr-v2 -o jsonpath='{.spec.clusterIP}')
fi

ADMIN_TOKEN=$(kubectl get secret cohere-asr-secrets -o jsonpath='{.data.admin-token}' | base64 -d)

echo -e "${YELLOW}Step 1: Setting feature flag to 0%...${NC}"
curl -X POST "http://${SERVICE_IP}:2001/admin/features/use_new_realtime/percentage" \
  -d '{"percentage": 0}' \
  -H "Authorization: Bearer ${ADMIN_TOKEN}"
echo -e "${GREEN}Feature flag set to 0%${NC}"

echo -e "${YELLOW}Step 2: Verifying rollback...${NC}"
sleep 2
FEATURES=$(curl -s -H "Authorization: Bearer ${ADMIN_TOKEN}" "http://${SERVICE_IP}:2001/admin/features")
echo "Features: ${FEATURES}"

echo -e "${YELLOW}Step 3: Health check...${NC}"
HEALTH=$(curl -s "http://${SERVICE_IP}:2001/health")
echo "Health: ${HEALTH}"

echo ""
echo -e "${GREEN}=== Rollback Complete ===${NC}"
echo "All traffic now on v1 (old engine)"
echo "Monitor for 5 minutes to ensure stability"
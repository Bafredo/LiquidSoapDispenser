#!/usr/bin/env bash
set -e

echo "=================================================="
echo " Launching Smart Liquid Dispenser Deployment"
echo " Target Host: ${DEPLOY_HOST:-YOUR_SERVER_IP}"
echo "=================================================="

python3 "$(dirname "$0")/deploy.py"

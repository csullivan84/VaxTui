#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

echo "==> Running Shelley CI Tests"
echo ""

echo "==> Installing UI dependencies..."
cd ui
pnpm install --frozen-lockfile
cd ..

echo ""
echo "==> Running TypeScript type check..."
cd ui
pnpm run type-check
pnpm run type-check:vue
cd ..

echo ""
echo "==> Running ESLint..."
cd ui
pnpm run lint
cd ..

echo ""
echo "==> Running UI unit tests..."
cd ui
pnpm test
cd ..

echo ""
echo "==> Building UI..."
cd ui
pnpm run build
cd ..

echo ""
echo "==> Preparing embedded assets..."
make exe-scroll templates

echo ""
echo "==> Running Go tests..."
go test -v ./...

echo ""
echo "==> Running Playwright E2E tests..."
cd ui
npx playwright install --with-deps chromium
npx playwright test
cd ..

echo ""
echo "==> All Shelley tests passed! ✓"

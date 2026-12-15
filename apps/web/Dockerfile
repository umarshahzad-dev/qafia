FROM node:22-alpine
WORKDIR /repo

RUN corepack enable && corepack prepare pnpm@12.29.0 --activate

COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY apps/web/package.json ./apps/web/package.json
COPY packages/api-client/package.json ./packages/api-client/package.json

RUN pnpm install --frozen-lockfile

COPY apps/web ./apps/web
COPY packages/api-client ./packages/api-client

EXPOSE 5173
CMD ["pnpm", "--filter", "web", "dev"]

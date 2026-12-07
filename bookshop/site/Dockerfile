# site's image (w17ctl target frontend add wrote it; it is yours now).
#
# Build context: site (w17/infra.yaml workloads.site.frontend.context).
# Two stages: prod, what a deploy builds (build.target: prod) and what
# `w17ctl stack up` runs; dev, the dev server over a bind mount of the context
# (`w17ctl stack up --dev site`). The generated client (api) must be
# in the context when it builds: codegen writes it first.

FROM node:22.23.5-alpine@sha256:4e5e4d771c83a7427bf92fa7706b43a3bb0e0374ff2583319a4af2e46e05e694 AS deps
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0 COREPACK_HOME=/opt/corepack NEXT_TELEMETRY_DISABLED=1
WORKDIR /app
# The whole context, so a workspace's members are there for the install.
COPY . .
RUN npm ci --no-audit --no-fund

FROM deps AS build
WORKDIR /app
RUN npm run build

FROM node:22.23.5-alpine@sha256:4e5e4d771c83a7427bf92fa7706b43a3bb0e0374ff2583319a4af2e46e05e694 AS prod
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
WORKDIR /app
COPY --from=build --chown=node:node /app/.next/standalone ./
COPY --from=build --chown=node:node /app/.next/static ./.next/static
COPY --from=build --chown=node:node /app/public ./public
USER node
EXPOSE 3000
CMD ["node", "server.js"]

FROM deps AS dev
ENV HOSTNAME=0.0.0.0 PORT=3000
WORKDIR /app
EXPOSE 3000
CMD ["npm", "run", "dev"]

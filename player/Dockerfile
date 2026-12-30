FROM node:24-alpine AS build
WORKDIR /app
COPY player/package.json player/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY player/index.html player/tsconfig.json player/vite.config.js ./
COPY player/src ./src
COPY player/public ./public
RUN npm run build

FROM nginx:1.29-alpine
COPY deploy/helm/peerphonic/files/player.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist/ /usr/share/nginx/html/
RUN sed -i 's/peerphonic:8080/127.0.0.1:8080/g' /etc/nginx/conf.d/default.conf && \
    nginx -t && \
    sed -i 's/127.0.0.1:8080/peerphonic:8080/g' /etc/nginx/conf.d/default.conf && \
    touch /var/run/nginx.pid && \
    chown -R nginx:nginx /var/run/nginx.pid /var/cache/nginx

USER nginx
EXPOSE 8080

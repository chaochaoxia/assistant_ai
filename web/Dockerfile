# 多阶段构建前端静态资源与 Nginx 反代容器
FROM node:22-alpine AS builder

WORKDIR /web

RUN npm config set registry https://registry.npmmirror.com

COPY web/package.json web/package-lock.json ./
RUN npm ci

COPY web/ ./
RUN npm run build

FROM nginx:1.27-alpine

COPY deploy/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=builder /web/dist /usr/share/nginx/html

EXPOSE 80

CMD ["nginx", "-g", "daemon off;"]

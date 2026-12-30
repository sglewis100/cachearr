# Reverse proxy

A reverse proxy gives Cachearr a name of its own and HTTPS. These examples use `cachearr.example.com`; change it to yours. Cachearr needs its own subdomain, because a subfolder such as `example.com/cachearr` isn't supported yet.

Whichever you use:

- Put the proxy and Cachearr on the same Docker network, so that it can reach `http://cachearr:8484`. You can then remove Cachearr's `ports`, so that people only get in through the proxy.
- Pass on `Host` and `X-Forwarded-Proto`. Cachearr then marks its sign-in cookie as HTTPS only, and can tell its own page from other sites.
- Don't buffer. Pages update live over a connection that stays open. Cachearr asks nginx for this by itself, and the others do it already.
- Allow large uploads, or restoring a backup fails.
- In Cachearr, open Services, then Notifications, and enter the new address, so links in messages use it.

## Tell Cachearr about your proxy

Cachearr slows down repeated wrong passwords, by account and by address. Behind a proxy, everyone seems to have the proxy's address, so someone guessing passwords can briefly slow down sign-in for others. To count by each visitor's own address:

1. Open Cachearr through your proxy and go to **Settings**, then **Users**.
2. Under **Reverse Proxy**, enter your proxy's container name, such as `swag`, and save. If Cachearr noticed the proxy, there's a button that fills it in.
3. **Your own address** at the bottom should now be your device's, not the proxy's.

Only name proxies that are yours, because Cachearr believes what they say about who's visiting. Turn on two-step sign-in for admins either way.

## If you also sign in at the proxy

With Authelia or something like it in front, other apps can't get past its sign-in. Leave these addresses out of it if you use them that way. Cachearr still checks a key or a session for each:

| Address | For |
|---|---|
| `/api/` and `/mcp` | [Apps with an API key](api.md) |
| `/radarr/` and `/sonarr/` | Bazarr |

## nginx

```nginx
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name cachearr.example.com;

    ssl_certificate     /etc/nginx/certs/fullchain.pem;
    ssl_certificate_key /etc/nginx/certs/privkey.pem;

    client_max_body_size 0;

    location / {
        proxy_pass http://cachearr:8484;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 1h;
    }
}

server {
    listen 80;
    listen [::]:80;
    server_name cachearr.example.com;
    return 301 https://$host$request_uri;
}
```

## SWAG

Save this as `nginx/proxy-confs/cachearr.subdomain.conf` in SWAG's config folder, then restart SWAG. Its own `proxy.conf` passes on everything needed. Your certificate has to cover `cachearr`, by a wildcard or in `SUBDOMAINS`.

```nginx
server {
    listen 443 ssl;
    listen [::]:443 ssl;

    server_name cachearr.*;

    include /config/nginx/ssl.conf;

    client_max_body_size 0;

    location / {
        include /config/nginx/proxy.conf;
        include /config/nginx/resolver.conf;
        set $upstream_app cachearr;
        set $upstream_port 8484;
        set $upstream_proto http;
        proxy_pass $upstream_proto://$upstream_app:$upstream_port;
    }
}
```

## Nginx Proxy Manager

Add a proxy host:

| Tab | Setting | Value |
|---|---|---|
| Details | Domain Names | `cachearr.example.com` |
| Details | Scheme | `http` |
| Details | Forward Hostname / IP | `cachearr` |
| Details | Forward Port | `8484` |
| Details | Cache Assets | Off |
| Details | Block Common Exploits | On |
| SSL | SSL Certificate | Yours, or request a new one |
| SSL | Force SSL | On |

If restoring a large backup fails, add this under Advanced:

```nginx
client_max_body_size 0;
```

## Traefik

Add this to Cachearr in `compose.yaml`. `websecure` and `letsencrypt` are the names of your HTTPS entry point and certificate resolver; change them if yours differ.

```yaml
    labels:
      traefik.enable: "true"
      traefik.http.routers.cachearr.rule: Host(`cachearr.example.com`)
      traefik.http.routers.cachearr.entrypoints: websecure
      traefik.http.routers.cachearr.tls.certresolver: letsencrypt
      traefik.http.services.cachearr.loadbalancer.server.port: "8484"
```

If Cachearr is on more than one network, also add `traefik.docker.network` with the one Traefik uses.

## Caddy

Caddy gets the certificate and passes on everything needed by itself.

```caddy
cachearr.example.com {
    reverse_proxy cachearr:8484
}
```

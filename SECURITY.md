# Security

## Reporting a problem

Please don't open a public issue for a security problem. Report it privately instead: open the repository's **Security** tab on GitHub and choose **Report a vulnerability**.

Say which version you use, what someone could do, and the steps to see it happen. Leave out your own passwords, API keys and addresses.

An answer can take a few days.

## Supported versions

Only the newest version gets security fixes. If you use an older one, update first.

## Keeping your Cachearr safe

- Update regularly.
- Use a long password, and turn on two-step sign-in.
- To reach Cachearr from outside your home, use HTTPS. The [reverse proxy guide](docs/reverse-proxy.md) shows how.
- Don't put `docker.sock` or your whole disk into the container. Cachearr doesn't need them.
- Give a password to the services around it too, such as Prowlarr and Decypharr. Don't publish the ports of those that have no sign-in.

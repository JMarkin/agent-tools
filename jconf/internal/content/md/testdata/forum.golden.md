[Forum](https://example.com/)[New](https://example.com/new)

# Why does my TLS handshake fail?

bob

The server answers with a reset after ClientHello.

alice

Your ALPN list probably lacks h2. Try:

```
curl -v --tls-max 1.2 https://example.com
```

bob

That was it, thanks.

Sign in to reply

[Intro](https://example.com/docs/intro)[Config](https://example.com/docs/config)

# Configuration reference

jget reads configuration from three sources, applied in order.

```toml
format = "json"
max_tokens = 4000
```

## Environment

```sh
export JGET_ARCHIVE_DIR=/tmp/archive
```

| Variable         | Meaning           |
|------------------|-------------------|
| JGET\_ARCHIVE    | 0 disables writes |
| JGET\_STATE\_DIR | sessions and keys |

Inline code such as `--format json` is fine.

[Privacy](https://example.com/privacy)

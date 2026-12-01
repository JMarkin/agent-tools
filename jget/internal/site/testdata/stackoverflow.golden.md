I need the readable text of a page, not the raw markup.

```
body, _ := io.ReadAll(resp.Body)
```

Use `goquery` for the selection and a converter for the markdown.

Readability first, then convert. It drops the navigation for you.

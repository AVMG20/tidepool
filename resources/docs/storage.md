# Storage & image transforms

Storage keeps files in buckets on the server's disk. Images can be resized and converted on the fly, and the results are cached.

## Creating a bucket

Create buckets on the dashboard's **Storage** page or with the management API. Public buckets can be read without a key.

```ts
await tp.storage.createBucket('avatars', { public: true, file_size_limit: 5_000_000, allowed_mime_types: ['image/*'] })
```

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/buckets \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"name": "avatars", "public": true, "file_size_limit": 5000000, "allowed_mime_types": ["image/*"]}'
```

Names are 1-63 lowercase letters, digits, dashes or underscores. `PATCH /buckets/<name>` changes the settings and `DELETE` removes the bucket with its files.

## Who can read and write

| Action | Public bucket | Private bucket |
| --- | --- | --- |
| Download, render | anyone | `data:read` |
| Upload, delete | `data:write` | `data:write` |

The anon key can download from private buckets but not upload. Signed-in users can upload and delete.

## Uploading files

`upload()` replaces any file at the same path. Folders are slashes in the path.

```ts
const { data, error } = await tp.storage.from('avatars').upload(`users/${userId}.png`, file)
```

```bash
curl -X PUT https://your-tidepool.example.com/storage/v1/<ref>/object/avatars/users/42.png \
  -H "Authorization: Bearer <user-token-or-service-key>" \
  -H "Content-Type: image/png" \
  --data-binary @me.png
```

A `POST` with a multipart `file` field works too. The response describes the stored file:

```json
{ "bucket": "avatars", "name": "users/42.png", "size": 48213, "content_type": "image/png", "etag": "\"9f2c…\"", "updated_at": "…" }
```

A file over the bucket's limit returns `413`, a type it doesn't accept `415`, and a full storage quota `507`.

## Downloading files

```ts
const { data: blob } = await tp.storage.from('avatars').download('users/42.png')
```

```bash
curl https://your-tidepool.example.com/storage/v1/<ref>/object/avatars/users/42.png -o 42.png
```

Private buckets need an `Authorization` header. Public files are cacheable for an hour.

## Getting a public URL

`getPublicUrl()` builds the URL without a request.

```ts
const { data } = tp.storage.from('avatars').getPublicUrl('users/42.png')

data.publicUrl // https://…/storage/v1/<ref>/object/avatars/users/42.png
```

## Listing files

Listing goes through the management API, so it needs a service key. It returns up to 1000 files.

```ts
const { data: files } = await tp.storage.from('avatars').list('users/')
```

```bash
curl 'https://your-tidepool.example.com/api/v1/projects/<ref>/buckets/avatars/objects?prefix=users/' \
  -H "Authorization: Bearer tp_sk_..."
```

## Deleting files

```ts
await tp.storage.from('avatars').remove(['users/42.png', 'users/43.png'])
```

```bash
curl -X DELETE https://your-tidepool.example.com/storage/v1/<ref>/object/avatars/users/42.png \
  -H "Authorization: Bearer <user-token-or-service-key>"
```

## Resizing images

JPEG, PNG, GIF and WebP files can be rendered at another size or format through `/render`, which takes the same bucket and path as `/object`.

```ts
const { data } = tp.storage.from('avatars').getPublicUrl('users/42.png', {
  transform: { width: 256, height: 256, fit: 'cover', format: 'webp', quality: 80 },
})
```

```
https://your-tidepool.example.com/storage/v1/<ref>/render/avatars/users/42.png?width=256&height=256&fit=cover&format=webp&quality=80
```

| Parameter | Values | Default |
| --- | --- | --- |
| `width`, `height` | 1-5000 px; give one to keep the aspect ratio | source size |
| `fit` | `cover`, `contain`, `fill` | `cover` |
| `format` | `webp`, `jpeg`, `png` | source format |
| `quality` | 1-100 | 80 |

Renders follow the same read rules as downloads. Images over 50 megapixels are refused.

## Responsive images

Point `srcset` at a few widths of the same file.

```html
<img
  src="https://your-tidepool.example.com/storage/v1/<ref>/render/photos/beach.jpg?width=800&format=webp"
  srcset="https://your-tidepool.example.com/storage/v1/<ref>/render/photos/beach.jpg?width=400&format=webp 400w,
          https://your-tidepool.example.com/storage/v1/<ref>/render/photos/beach.jpg?width=1600&format=webp 1600w"
  sizes="(max-width: 800px) 100vw, 800px"
  alt="The beach at low tide"
>
```

## The render cache

Rendered variants are cached under `storage/cache/images` and evicted least recently used first once the cache passes `TIDEPOOL_IMAGE_CACHE_BYTES` (1 GB by default). Overwriting or deleting a file removes its variants.

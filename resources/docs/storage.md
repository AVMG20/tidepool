# Storage & image transforms

Storage keeps files in buckets on the server's disk. Images can be resized and converted on the fly, and the results are cached.

## Creating a bucket

Create buckets on the dashboard's **Storage** page, with the management API or over MCP. Each bucket has a read rule and a write rule.

```ts
await tp.storage.createBucket('avatars', { read_access: 'public', write_access: 'owner', allowed_mime_types: ['image/*'] })
```

```bash
curl -X POST https://your-tidepool.example.com/api/v1/projects/<ref>/buckets \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"name": "avatars", "read_access": "public", "write_access": "owner", "allowed_mime_types": ["image/*"]}'
```

Names are 1-63 lowercase letters, digits, dashes or underscores. `PATCH /buckets/<name>` changes the settings (only the fields you send) and `DELETE` removes the bucket with its files. `"public": true` is shorthand for `"read_access": "public"`.

## Who can read and write

`read_access` decides who may download a file (and its image renders); `write_access` who may upload, overwrite and delete.

| Rule | Read | Write |
| --- | --- | --- |
| `public` | anyone with the URL, no key needed | not available |
| `authenticated` | any signed-in user | any signed-in user, any path |
| `owner` (default) | a signed-in user, only files in their own folder | a signed-in user, only in their own folder |
| `service` | only the service role | only the service role |

A user's own folder is every path that starts with their id and a slash: `{user_id}/avatar.png`, `{user_id}/docs/cv.pdf`. The rule only looks at the path, so it holds however the file got there. Tidepool also records who uploaded each file, which is what the per-user limits count.

The service role (service keys, the dashboard, account tokens and MCP with a service key) can always read and write every bucket. The anon key, which ships in your app, can read `public` buckets and never uploads or deletes. Signed-in users send their JWT. A denied request gets `401` without a key and `403` with one, with a message saying which rule applied.

```ts
const { data: { user } } = await tp.auth.getUser()
await tp.storage.from('avatars').upload(`${user.id}/avatar.png`, file)
```

## Limits

Every bucket comes with limits that keep a single user or script from filling your disk. The defaults are generous, so most apps never change them:

| Setting | Default | Applies to |
| --- | --- | --- |
| `file_size_limit` | 50 MB per file | everyone, including the service role |
| `user_uploads_per_minute` | 60 per signed-in user | end users |
| `bucket_uploads_per_minute` | 1,000 for all users together | end users |
| `max_objects_per_user` | 1,000 files per user | end users |
| `max_bytes_per_user` | no limit | end users |

Deletes are limited at the same rates as uploads, counted separately. Replacing one of your own files only counts its change in size. Replacing someone else's file (possible in `authenticated` buckets) makes it yours, so it counts toward your limits and no longer toward theirs. Send `null` to restore a default and `0` to remove a limit; set them in the bucket's **Limits** section on the dashboard, with `PATCH /buckets/<name>`, or over MCP:

```bash
curl -X PATCH https://your-tidepool.example.com/api/v1/projects/<ref>/buckets/avatars \
  -H "Authorization: Bearer tp_sk_..." \
  -H "Content-Type: application/json" \
  -d '{"file_size_limit": 2000000, "user_uploads_per_minute": 10, "max_objects_per_user": null}'
```

No bucket can take files larger than the install's ceiling, `TIDEPOOL_MAX_UPLOAD_BYTES` (512 MB by default), and a `file_size_limit` of `0` means up to that ceiling. Your account's storage quota applies on top of all of these.

| Status | Code | When |
| --- | --- | --- |
| `413` | `payload_too_large` | the file is over `file_size_limit` |
| `415` | `unsupported_media_type` | the bucket doesn't take this type |
| `429` | `too_many_requests` | too many uploads or deletes; `Retry-After` says how many seconds to wait |
| `403` | `limit_exceeded` | the user has reached `max_objects_per_user` or `max_bytes_per_user` |
| `507` | `quota_exceeded` | the account's storage quota is used up |

## Storage hooks

Go functions can check uploads before they're stored and react to stored and deleted files. Attach a hook to the table `storage.<bucket>` (or `storage.*` for every bucket):

| Event | Runs | Can reject |
| --- | --- | --- |
| `before_upload` | after the file is received, before it is stored | yes, with `tidepool.Reject` |
| `on_upload` | after the file is stored, asynchronously | no |
| `on_delete` | after the file is deleted, asynchronously | no |

The hook sees the file as `bucket`, `name`, `size` and `content_type` in `w.New` (`w.Old` for `on_delete`), and the uploader as `w.User`:

```go
func Hook(ctx *tidepool.Context, w *tidepool.Write) error {
	if w.New["content_type"] == "image/gif" {
		return tidepool.Reject(415, "no GIFs in this bucket")
	}
	return nil
}
```

See [Hooks](/docs/hooks#storage-hooks) for the details.

## Uploading files

`upload()` replaces any file at the same path. Folders are slashes in the path.

```ts
const { data, error } = await tp.storage.from('avatars').upload(`${user.id}/avatar.png`, file)
```

```bash
curl -X PUT https://your-tidepool.example.com/storage/v1/<ref>/object/avatars/<user_id>/avatar.png \
  -H "Authorization: Bearer <user-token-or-service-key>" \
  -H "Content-Type: image/png" \
  --data-binary @me.png
```

A `POST` with a multipart `file` field works too. The response describes the stored file:

```json
{ "bucket": "avatars", "name": "users/42.png", "size": 48213, "content_type": "image/png", "etag": "\"9f2c…\"", "updated_at": "…" }
```

A file over the bucket's size limit returns `413`, a type it doesn't accept `415`, too many uploads `429`, and a full storage quota `507` (see [Limits](#limits)).

## Downloading files

```ts
const { data: blob } = await tp.storage.from('avatars').download('users/42.png')
```

```bash
curl https://your-tidepool.example.com/storage/v1/<ref>/object/avatars/users/42.png -o 42.png
```

Buckets that aren't public need an `Authorization` header (or `?apikey=`) that their read rule allows. Public files are cacheable for an hour.

## Getting a public URL

`getPublicUrl()` builds the URL without a request.

```ts
const { data } = tp.storage.from('avatars').getPublicUrl('users/42.png')

data.publicUrl // https://…/storage/v1/<ref>/object/avatars/users/42.png
```

## Listing files

Listing goes through the management API. A service key lists any bucket and the anon key only `public` buckets, so don't rely on hard-to-guess names to hide files in a public bucket; end users' JWTs can't list. It returns up to 1000 files, each with its name, size, content type, ETag and last update.

```ts
const { data: files } = await tp.storage.from('avatars').list('users/', { limit: 100, offset: 0 })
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

# Personal Site Backend API Documentation

## Authentication APIs

### POST /auth/register
**Description**: Register a new user account. A Verification Email is sent to the address (see `GET /auth/verify`); the account is created as unverified.

**Request Body**:
```json
{
  "email": "user@example.com",
  "password": "password123",
  "nickname": "username"
}
```

**Request Body Schema**:
- `email` (string, required): User's email address (must be valid email format)
- `password` (string, required): User's password (minimum 8 characters)
- `nickname` (string, required): User's display name (maximum 64 characters)

**Success Response (200)**:
```json
{
  "message": "User registered successfully",
  "user_id": 1,
  "verification_email_sent": true
}
```
`verification_email_sent` is `false` when the email could not be sent. Registration still succeeds; the user can ask again with `GET /auth/verify-request`.

**Error Responses**:
- `400 Bad Request`: Invalid input data
  ```json
  {
    "error": "Key: 'registerRequest.Email' Error:Field validation for 'Email' failed on the 'required' tag"
  }
  ```
- `409 Conflict`: The email already belongs to a password account
  ```json
  {
    "error": "Email already registered"
  }
  ```
- `500 Internal Server Error`: Server error during registration
  ```json
  {
    "error": "Failed to create user"
  }
  ```

---

### POST /auth/login
**Description**: Login with email and password. Sets an `auth_token` cookie for the session (`HttpOnly`, `Secure`, `SameSite=Lax`), so the frontend must be on the same site as the API.

**Request Body**:
```json
{
  "email": "user@example.com",
  "password": "password123"
}
```

**Request Body Schema**:
- `email` (string, required): User's email address (must be valid email format)
- `password` (string, required): User's password (minimum 8 characters)

**Success Response (200)**:
```json
{
  "user_id": 1,
  "message": "Login successful",
  "role": "user",
  "nickname": "username",
}
```

**Response Schema**:
- `user_id` (uint): User's unique identifier
- `message` (string): Success message
- `role` (string): User's role (e.g., "user", "admin")
- `nickname` (string): User's display name

**Error Responses**:
- `400 Bad Request`: Invalid input data
  ```json
  {
    "error": "Key: 'loginRequest.Email' Error:Field validation for 'Email' failed on the 'required' tag"
  }
  ```
- `401 Unauthorized`: Invalid credentials
  ```json
  {
    "error": "Invalid email or password"
  }
  ```
- `500 Internal Server Error`: Server error during login
  ```json
  {
    "error": "Failed to generate token"
  }
  ```

---

### POST /auth/logout
**Description**: Logout user and clear authentication cookie. Removes the `auth_token` cookie.

**Success Response (200)**:
```json
{
  "message": "Logged out successfully"
}
```

**Error Responses**:
- `500 Internal Server Error`: Server error during logout
  ```json
  {
    "error": "Failed to logout"
  }
  ```

---

### POST /auth/change-password
**Description**: Change user's password (requires login first)

**Request Body**:
```json
{
  "old_password": "oldpassword123",
  "new_password": "newpassword123"
}
```

**Request Body Schema**:
- `old_password` (string, required): Current password (minimum 8 characters)
- `new_password` (string, required): New password (minimum 8 characters)

**Success Response (200)**:
```json
{
  "message": "Password changed successfully"
}
```

**Error Responses**:
- `400 Bad Request`: Invalid input data
  ```json
  {
    "error": "Key: 'changePasswordRequest.OldPassword' Error:Field validation for 'OldPassword' failed on the 'required' tag"
  }
  ```
- `401 Unauthorized`: Missing or invalid token, or incorrect old password
  ```json
  {
    "error": "Unauthorized"
  }
  ```
  ```json
  {
    "error": "Old password is incorrect"
  }
  ```
- `403 Forbidden`: Password change not allowed for this account type
  ```json
  {
    "error": "Password change only allowed for password-based accounts"
  }
  ```
- `500 Internal Server Error`: Server error during password change
  ```json
  {
    "error": "Failed to update password"
  }
  ```

### GET /auth/verify
**Description**: The target of the Verification Link in a Verification Email. Marks the user as verified, then redirects the browser to the frontend page configured in `FRONTEND_VERIFY_REDIRECT`. It does **not** use the login cookie; the token in the link is the credential. The link works for `VERIFY_TOKEN_EXPIRATION` (default 1 hour) and only for verifying an email: it can never be used to log in.

**Query Parameters**:
- `token` (string, required): the token from the link

**Responses**:
- `302 Found`: redirect to `FRONTEND_VERIFY_REDIRECT` with query parameters:
  - `verified=success` (also when the user was already verified)
  - `verified=failed&reason=expired`: the link is older than its validity period
  - `verified=failed&reason=invalid`: the token is missing, malformed, forged, or not a verification token
  - `verified=failed&reason=not_found`: the user no longer exists
- `500 Internal Server Error`: database error
- `503 Service Unavailable`: `FRONTEND_VERIFY_REDIRECT` is not configured (nothing is changed)

**Notes**:
- The redirect target is fixed in config; it is never taken from the request.
- This is a plain `GET` that takes effect immediately, so a mail scanner that pre-fetches links can verify an account its owner never clicked. Do not use `verified` as a trust anchor (account linking, password reset, ...) until this becomes a two-step flow. See `docs/adr/0001-verify-email-on-get.md`.

---

### GET /auth/verify-request
**Description**: Sends the logged-in user a new Verification Email, to their own address. Requires authentication (cookie).

**Success Response (200)**:
```json
{ "message": "Verification email sent" }
```
or, if the user is already verified (nothing is sent):
```json
{ "message": "Email already verified" }
```

**Error Responses**:
- `400 Bad Request`: the account has no real email address (a provider hid it), so nothing can be delivered
- `401 Unauthorized`: not logged in
- `404 Not Found`: the user no longer exists
- `502 Bad Gateway`: the mail service failed to send
- `503 Service Unavailable`: `VERIFY_FROM` is not configured

**Notes**:
- Repeated requests within the same 5-minute window send the same email (same idempotency key), so a double click does not send two.
- This endpoint has no rate limit: neither the backend nor the Caddy reverse proxy enforces one.

---

### GET /auth/login-github
Description: Start GitHub OAuth login flow. Optionally accept a `redirect` query param to indicate where the browser should be redirected after a successful login.

Query Parameters:
- `redirect` (string, optional): A full `http(s)` URL to redirect to on success. Its origin (scheme, host, port) must be listed in `OAUTH_REDIRECT_ALLOWED_ORIGINS`.

Response:
- 302 Redirect to GitHub authorization URL

Notes:
- The server encodes a nonce and the `redirect` value into the OAuth `state` parameter.
- The nonce is also set in an HTTP-only cookie (10 minutes) that the callback checks. Open this endpoint as a top-level navigation on the `PUBLIC_BASE_URL` host, or the callback will not receive the cookie.
- With several tabs logging in through the same provider, only the last one started succeeds.
- `400 Bad Request`: `redirect` is not allowed

### GET /auth/login-github-callback
Description: OAuth callback endpoint for GitHub. Exchanges the authorization code for a token, creates or finds the user, sets the `auth_token` HTTP-only cookie, and then redirects back to the provided `redirect` URL if present. If no `redirect` is provided, returns JSON.

Reads:
- `state` (from GitHub): contains an encoded object with fields `n` (nonce) and `r` (redirect URL).
- `oauth_state_<provider>` cookie: must match `n`.

On success with redirect present:
- 302 Redirect to the `redirect` URL with the following query parameters appended:
  - `login=success`
  - `user_id` (number)
  - `message` (string): "GitHub login successful"
  - `role` (string)
  - `nickname` (string)

On success without redirect:
- 200 JSON:
```json
{
  "message": "GitHub login successful",
  "user_id": 1,
  "role": "user",
  "nickname": "username"
}
```

Error Responses:
- `400 Bad Request`: Invalid or expired `state`, `redirect` not allowed, or missing `code`
- `401 Unauthorized`: Code exchange failed
- `500 Internal Server Error`: OAuth not configured, DB or token errors

---

### GET /auth/login-google
Description: Start Google OAuth login flow. Optionally accept a `redirect` query param to indicate where the browser should be redirected after a successful login.

Query Parameters:
- `redirect` (string, optional): A full `http(s)` URL to redirect to on success. Its origin (scheme, host, port) must be listed in `OAUTH_REDIRECT_ALLOWED_ORIGINS`.

Response:
- 302 Redirect to Google authorization URL

Notes:
- The server encodes a nonce and the `redirect` value into the OAuth `state` parameter.
- The nonce is also set in an HTTP-only cookie (10 minutes) that the callback checks. Open this endpoint as a top-level navigation on the `PUBLIC_BASE_URL` host, or the callback will not receive the cookie.
- With several tabs logging in through the same provider, only the last one started succeeds.
- `400 Bad Request`: `redirect` is not allowed

### GET /auth/login-google-callback
Description: OAuth callback endpoint for Google. Exchanges the authorization code, creates or finds the user, sets the `auth_token` HTTP-only cookie, and then redirects back to the provided `redirect` URL if present. If no `redirect` is provided, returns JSON.

Reads:
- `state` (from Google): contains an encoded object with fields `n` (nonce) and `r` (redirect URL).
- `oauth_state_<provider>` cookie: must match `n`.

On success with redirect present:
- 302 Redirect to the `redirect` URL with the following query parameters appended:
  - `login=success`
  - `user_id` (number)
  - `message` (string): "Google login successful"
  - `role` (string)
  - `nickname` (string)

On success without redirect:
- 200 JSON similar to GitHub callback.

Error Responses:
- `400 Bad Request`: Invalid or expired `state`, `redirect` not allowed, or missing `code`
- `401 Unauthorized`: Code exchange failed
- `500 Internal Server Error`: OAuth not configured, DB or token errors

Verification: a Google user starts verified only if Google reports the email as verified. Otherwise the user can still log in but starts unverified, and a Verification Email is sent once, when the account is created. An existing unverified user becomes verified at a later login if the provider then vouches for the email; a verified user is never downgraded. The same rule applies to GitHub (only the primary verified email counts), and accounts with only a placeholder address are never mailed.

---

## Authentication Flow

1. **Register**: Create a new account using `/auth/register`. Or you don't need to do that if you use OAuth.
2. **Login**: Authenticate using `/auth/login` and you don't need to manage any thing about session. Or use `/auth/login-{3rd-platform}` to use OAuth login.
3. **Access Protected Resources**: token will saved in http only cookie
4. **Change Password**: Use `/auth/change-password` with valid authentication
5. **Verify Email**: Password accounts start unverified and get a Verification Email on register. Opening its link (`GET /auth/verify`) verifies the account; `GET /auth/verify-request` sends a new email. Third-party accounts are verified when the provider vouches for the email.

---

## Storage APIs
**Description**:
```
All users can access its own storage and users who have not logged in share a storage.

Don't upload any thing you don't want to share whit admins here. Admins could see all your files.
```

### POST /storage/folder/*folder_path
**Description**: Create a new folder in the storage system

**Path Parameters**:
- `folder_path` (string, required): The folder path to create (supports nested paths, e.g., `/documents/2024/reports`)

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
```json
{
  "message": "Directory created successfully"
}
```

**Error Responses**:
- `500 Internal Server Error`: Failed to create directory
  ```json
  {
    "error": "Failed to create directory"
  }
  ```

**Example**:
```bash
POST /storage/folder/documents/2024/reports
```

---

### GET /storage/folder/*folder_path
**Description**: List contents of a folder

**Path Parameters**:
- `folder_path` (string, required): The folder path to list (supports nested paths, e.g., `/documents/2024`)

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
```json
[
    {
        "is_dir": true,
        "name": "test",
        "size": 4096,
        "mime": "inode/directory"
    },
    {
        "is_dir": false,
        "name": "test.txt",
        "size": 3,
        "mime": "text/plain; charset=utf-8"
    }
]
```

**Response Schema**:
  - `name` (string): File or folder name
  - `is_dir` (bool): Whether it is a folder
  - `size` (number): File or folder size in bytes
  - `mime` (string): MIME type. Directories are always `inode/directory`; files are guessed from the extension, falling back to content sniffing and then `application/octet-stream`

**Note**: If the folder path can't be read (e.g. it doesn't exist), the response is `200` with an empty object `{}` rather than an empty array or an error.

**Error Responses**:
- `500 Internal Server Error`: Failed to resolve the folder path
  ```json
  {
    "error": "Failed to list folder contents"
  }
  ```

**Example**:
```bash
GET /storage/folder/documents/2024
```

---

### PATCH /storage/folder/*folder_path
**Description**: Update a folder

**Path Parameters**:
- `folder_path` (string, required): The current folder path to update

**Request Body**:
```json
{
  "path": "new folder path"
}
```

**Request Body Schema**:
- `path` (string, optional): The new folder path.


**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
```json
{
  "message": "Folder updated successfully"
}
```

**Error Responses**:
- `500 Internal Server Error`: Failed to update folder
  ```json
  {
    "error": "Failed to update folder"
  }
  ```
- `500 Internal Server Error`: Failed to rename folder
  ```json
  {
    "error": "Failed to move folder"
  }
  ```

**Example**:
```bash
PATCH /storage/folder/documents/old_name
```

---

### DELETE /storage/folder/*folder_path
**Description**: Delete a folder and all its contents

**Path Parameters**:
- `folder_path` (string, required): The folder path to delete

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
```json
{
  "message": "Folder deleted successfully"
}
```

**Error Responses**:
- `500 Internal Server Error`: Failed to delete folder
  ```json
  {
    "error": "Failed to delete folder"
  }
  ```

**Example**:
```bash
DELETE /storage/folder/documents/temp
```

---

### File download headers
Applies to `GET /storage/file/*file_path`, `GET /storage/share_file/:share_code` and `GET /storage/share_folder/:share_code/file/*file_path`. The type is chosen by file extension (case-insensitive), never by content.

| Extension | `Content-Type` | Behaviour |
|---|---|---|
| `png` `jpg` `jpeg` `gif` `webp` | matching image type | inline |
| `mp4` `webm` `mp3` `wav` `ogg` `m4a` | matching video/audio type | inline |
| `txt` `md` | `text/plain; charset=utf-8` | inline |
| `pdf` | `application/pdf` | inline |
| anything else (including `html`, `svg`, no extension) | `application/octet-stream` | download (`Content-Disposition: attachment`) |

Every response has `X-Content-Type-Options: nosniff`, and all but PDF have `Content-Security-Policy: sandbox`. The `mime` field of folder listings is informational and may differ from the download `Content-Type`.

---

### GET /storage/file/*file_path
**Description**: Download/retrieve a file from storage

**Path Parameters**:
- `file_path` (string, required): The file path to retrieve (supports nested paths, e.g., `/documents/2024/report.pdf`)

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
- Returns the file content; headers follow [File download headers](#file-download-headers)

**Error Responses**:
- `400 Bad Request`: Invalid file path
  ```json
  {
    "error": "Invalid path"
  }
  ```
- `404 Not Found`: File not found, or the path is a folder (list folders with `GET /storage/folder/*folder_path`)
- `423 Locked`: The file has an upload in progress (it exists on disk pre-allocated to its final size, but isn't fully written yet)
  ```json
  {
    "error": "File has an upload in progress"
  }
  ```

**Example**:
```bash
GET /storage/file/documents/2024/report.pdf
```

---

### POST /storage/file/*file_path
**Description**: Start a resumable upload session for a file. The client declares the final file size up front so the server can pre-allocate it, and receives back a `session_id` that every following `PUT` (and an eventual cancel) must present.

Calling this again for a path that already has an upload in progress is always allowed: it simply starts a brand new session and mints a new `session_id`. The previous session is implicitly invalidated — any `PUT` still carrying the old `session_id` is rejected with `403`, not merged into the new session's data.

If a *finished* file already exists at this path, starting a new upload overwrites it once the new upload completes (same behavior as before).

**Path Parameters**:
- `file_path` (string, required): The destination file path (supports nested paths, e.g., `/documents/2024/report.pdf`)

**Request Body** (`application/json`):
```json
{
  "size": 10485760
}
```
- `size` (integer, required): Final size of the file, in bytes. At most 2^63-1.

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (201)**:
```json
{
  "session_id": "5b1e7e0e-3c2b-4b8b-9f2a-2f7a6a6b9e10"
}
```

**Error Responses**:
- `400 Bad Request`: Invalid request payload
  ```json
  {
    "error": "Invalid request payload"
  }
  ```
- `400 Bad Request`: `size` is too large
  ```json
  {
    "error": "Invalid size"
  }
  ```
- `500 Internal Server Error`: Failed to create upload session
  ```json
  {
    "error": "Failed to create upload session"
  }
  ```

**Example**:
```bash
POST /storage/file/documents/large_video.mp4
Content-Type: application/json

{
  "size": 104857600
}
```

---

### PUT /storage/file/*file_path
**Description**: Write one segment of an in-progress upload at a given byte offset. There is no fixed chunk size or count — each call carries whatever range of bytes the client currently has (e.g. sized to its measured network speed) as a raw binary body, not multipart. Segments may be sent in any order and **in parallel**, as long as no segment overlaps one already written or in flight; a rejected segment changes nothing on disk, and a segment that fails mid-transfer can be sent again. The server tracks which byte ranges are still missing and reports completion once every byte has arrived.

**Path Parameters**:
- `file_path` (string, required): The file path an upload session was started for

**Query Parameters**:
- `session_id` (string, required): The session ID returned by `POST /storage/file/*file_path`
- `offset` (integer, required): Byte offset in the file where this segment starts

**Body**: raw binary — the bytes for this segment (`offset` to `offset + length`)

**Headers**:
- `Content-Length` (required): Segment length. Chunked transfer encoding is not accepted.
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
```json
{
  "status": "in_progress"
}
```
or, on the call that supplies the last missing byte range:
```json
{
  "status": "completed"
}
```

**Error Responses**:
- `400 Bad Request`: Missing `session_id`, or missing/invalid `offset`
  ```json
  {
    "error": "Missing session_id"
  }
  ```
- `400 Bad Request`: The segment ends past the declared `size`
  ```json
  {
    "error": "Write exceeds the declared file size"
  }
  ```
- `411 Length Required`: No `Content-Length`
  ```json
  {
    "error": "Content-Length is required"
  }
  ```
- `403 Forbidden`: `session_id` doesn't match the active session for this path (wrong, or superseded by a newer `POST`)
  ```json
  {
    "error": "Invalid or expired session_id"
  }
  ```
- `404 Not Found`: No active upload session for this path (never started, already finished, cancelled, or expired)
  ```json
  {
    "error": "Upload session not found"
  }
  ```
- `409 Conflict`: This segment overlaps a byte range that was already written or is being written
  ```json
  {
    "error": "Write overlaps with already written data"
  }
  ```
- `500 Internal Server Error`: Failed to write the segment to disk
  ```json
  {
    "error": "Failed to write chunk"
  }
  ```

**Example**:
```bash
PUT /storage/file/documents/large_video.mp4?session_id=5b1e7e0e-3c2b-4b8b-9f2a-2f7a6a6b9e10&offset=0
Content-Type: application/octet-stream

<binary bytes 0..2097151>

PUT /storage/file/documents/large_video.mp4?session_id=5b1e7e0e-3c2b-4b8b-9f2a-2f7a6a6b9e10&offset=2097152
Content-Type: application/octet-stream

<binary bytes 2097152..4194303>
```

---

### PATCH /storage/file/*file_path
**Description**: Update/move a file to a new location

**Path Parameters**:
- `file_path` (string, required): The current file path to update

**Request Body**:
```json
{
  "path": "/new/location/filename.ext"
}
```

**Request Body Schema**:
- `path` (string, optional): New file path (relative to storage root)

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
```json
{
  "message": "File updated successfully"
}
```

**Error Responses**:
- `400 Bad Request`: Invalid request payload
  ```json
  {
    "error": "Invalid request payload"
  }
  ```
- `400 Bad Request`: Invalid new file path
  ```json
  {
    "error": "Invalid new file path"
  }
  ```
- `423 Locked`: The source or destination path has an upload in progress
  ```json
  {
    "error": "File has an upload in progress"
  }
  ```
- `500 Internal Server Error`: Failed to update file
  ```json
  {
    "error": "Failed to update file"
  }
  ```
- `500 Internal Server Error`: Failed to move file
  ```json
  {
    "error": "Failed to move file"
  }
  ```

**Example**:
```bash
PATCH /storage/file/documents/old_name.txt
Content-Type: application/json

{
  "path": "/documents/renamed_file.txt"
}
```

---

### DELETE /storage/file/*file_path
**Description**: Delete a finished file from storage. Passing a `session_id` query parameter switches this into **cancelling an in-progress upload** instead (removes the pre-allocated data file and the session, matching the ID from `POST`) — the two are mutually exclusive.

**Path Parameters**:
- `file_path` (string, required): The file path to delete

**Query Parameters**:
- `session_id` (string, optional): If present, cancels the matching upload session instead of deleting a finished file

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (200)**:
```json
{
  "message": "File deleted successfully"
}
```
or, when cancelling with `session_id`:
```json
{
  "message": "Upload cancelled successfully"
}
```

**Error Responses**:
- `400 Bad Request`: Invalid file path
  ```json
  {
    "error": "Invalid path"
  }
  ```
- `403 Forbidden`: `session_id` given but it doesn't match the active session (cancel only)
- `404 Not Found`: `session_id` given but there is no active session for this path (cancel only)
- `423 Locked`: Plain delete (no `session_id`) attempted while the file has an upload in progress
  ```json
  {
    "error": "File has an upload in progress"
  }
  ```
- `500 Internal Server Error`: Failed to delete file / cancel upload

**Example**:
```bash
# Delete a finished file
DELETE /storage/file/documents/unwanted_file.txt

# Cancel an in-progress upload instead
DELETE /storage/file/documents/large_video.mp4?session_id=5b1e7e0e-3c2b-4b8b-9f2a-2f7a6a6b9e10
```

---

### Share APIs

Public, unauthenticated links into a file or folder in storage. A share code is created by the owner (or, for anonymous storage, by anyone — see [Storage Notes](#storage-notes)) and can then be used by anyone who has the code, without logging in.

- `expires_at` is enforced: requests against an expired share code are rejected with `410 Gone`.
- `use_count` is purely informational — it is incremented on every successful access but never enforced as a limit.
- `disabled` is reserved for a future "revoke a share" feature. Nothing sets it today, but the consuming endpoints already check it (`403 Forbidden`).
- A share code created for a file only works with `GET /storage/share_file/*share_code`; one created for a folder only works with the two `GET /storage/share_folder/...` endpoints. Using the wrong one is a `400 Bad Request`.

#### GET /storage/share_code/*file_or_folder_path
**Description**: Create a share code for a file or folder. Whether it's a file or a folder is auto-detected from disk — never taken from the caller — and the code always points at the caller's own storage (or the shared anonymous storage, if not logged in), the same scoping every other storage endpoint uses.

**Path Parameters**:
- `file_or_folder_path` (string, required): The file or folder path to share (supports nested paths, e.g., `/documents/2024`)

**Query Parameters**:
- `expires_in` (integer, optional): Lifetime of the share code in seconds. Defaults to `604800` (7 days) if omitted. Must be a positive integer no greater than `31536000` (1 year); out-of-range or non-numeric values are rejected rather than clamped.

**Headers**:
- `Cookie`: auth_token (optional) - Authentication cookie for user identification

**Success Response (201)**:
```json
{
  "data": {
    "code": "aZ3kQ9mN1pXeT7cW",
    "owner_id": null,
    "path": "documents/2024",
    "type": "folder",
    "expires_at": "2026-09-01T12:00:00Z",
    "use_count": 0,
    "disabled": false,
    "created_at": "2026-08-25T12:00:00Z",
    "updated_at": "2026-08-25T12:00:00Z"
  }
}
```

**Response Schema**:
  - `code` (string): The generated share code (16-character base62 string)
  - `owner_id` (number|null): ID of the user who created the share, or `null` if created while logged out
  - `path` (string): The shared path, relative to the owner's storage root
  - `type` (string): `"file"` or `"folder"`
  - `expires_at` (string): ISO 8601 timestamp after which the share code stops working
  - `use_count` (number): Number of times the share code has been used so far (informational only, not enforced)
  - `disabled` (bool): Always `false` today; reserved for a future revoke feature
  - `created_at` / `updated_at` (string): ISO 8601 timestamps

**Error Responses**:
- `400 Bad Request`: Invalid `expires_in`
  ```json
  {
    "error": "Invalid expires_in: must be a positive integer number of seconds"
  }
  ```
- `404 Not Found`: Path does not exist
  ```json
  {
    "error": "Path not found"
  }
  ```
- `500 Internal Server Error`: Failed to generate or persist the share code

**Example**:
```bash
GET /storage/share_code/documents/2024?expires_in=3600
```

---

#### GET /storage/share_file/:share_code
**Description**: Download the file a share code points at. Public — no authentication required.

**Path Parameters**:
- `share_code` (string, required): A share code created for a file

**Success Response (200)**:
- Returns the file content; headers follow [File download headers](#file-download-headers)

**Error Responses**:
- `400 Bad Request`: The share code exists but was created for a folder, not a file
  ```json
  {
    "error": "Share code type mismatch: expected file, got folder"
  }
  ```
- `403 Forbidden`: Share code is disabled
- `404 Not Found`: Share code does not exist
- `410 Gone`: Share code has expired
- `423 Locked`: The underlying file has an upload in progress

**Example**:
```bash
GET /storage/share_file/aZ3kQ9mN1pXeT7cW
```

---

#### GET /storage/share_folder/:share_code/file/*file_path
**Description**: Download a file nested inside a shared folder. `file_path` is resolved relative to the folder the share code points at, not the caller's storage root. Public — no authentication required.

**Path Parameters**:
- `share_code` (string, required): A share code created for a folder
- `file_path` (string, required): Path to the file, relative to the shared folder (supports nested paths, e.g., `sub/report.pdf`)

**Success Response (200)**:
- Returns the file content; headers follow [File download headers](#file-download-headers)

**Error Responses**:
- `400 Bad Request`: The share code was created for a file, not a folder; or `file_path` resolves outside the shared folder
- `403 Forbidden`: Share code is disabled
- `404 Not Found`: Share code does not exist
- `410 Gone`: Share code has expired
- `423 Locked`: The underlying file has an upload in progress

**Example**:
```bash
GET /storage/share_folder/aZ3kQ9mN1pXeT7cW/file/sub/report.pdf
```

---

#### GET /storage/share_folder/:share_code/folder/*folder_path
**Description**: List the contents of a folder nested inside a shared folder (or the shared folder's own root, if `folder_path` is empty). `folder_path` is resolved relative to the folder the share code points at. Public — no authentication required.

**Path Parameters**:
- `share_code` (string, required): A share code created for a folder
- `folder_path` (string, required): Path to the subfolder to list, relative to the shared folder; use `/` (i.e. a trailing slash with nothing after it) to list the shared folder's own root

**Success Response (200)**:
```json
[
    {
        "is_dir": true,
        "name": "sub",
        "size": 4096,
        "mime": "inode/directory"
    },
    {
        "is_dir": false,
        "name": "report.pdf",
        "size": 20480,
        "mime": "application/pdf"
    }
]
```

**Response Schema**: Same as [GET /storage/folder/*folder_path](#get-storagefolderfolder_path).

**Note**: If the resolved folder can't be read (e.g. it doesn't exist), the response is `200` with an empty object `{}`, matching `GET /storage/folder/*folder_path`.

**Error Responses**:
- `400 Bad Request`: The share code was created for a file, not a folder; or `folder_path` resolves outside the shared folder
- `403 Forbidden`: Share code is disabled
- `404 Not Found`: Share code does not exist
- `410 Gone`: Share code has expired

**Example**:
```bash
GET /storage/share_folder/aZ3kQ9mN1pXeT7cW/folder/sub
```

---

## Storage Notes

- All folder and file paths support nested directory structures
- Authentication is optional for storage operations.
- User have their own storage if they logged in and they share a storage with other users if they did not log in.
- Folder and file names are case-sensitive
- The `*folder_path` and `*file_path` parameters capture the entire path after `/folder/` or `/file/`
- **Path rules** (every storage and share endpoint, including the `path` field of `PATCH` bodies): paths are relative to your own storage and are normalised first, so `a/../b`, `a//b` and `b` name the same thing. A path that leads outside your storage (or, for a folder share, outside the shared folder) is rejected with `400 Bad Request`; symbolic links cannot be used to leave it either.
- The root of a storage cannot be deleted, renamed, moved onto, or uploaded to (`400 Bad Request`).
- A file upload is a two-step, resumable process: `POST` starts a session and returns a `session_id`, then one or more `PUT` calls (in any order, and safely in parallel, as long as byte ranges don't overlap) send the actual bytes at chosen offsets. The server reports `"status": "completed"` on the `PUT` call that supplies the last missing byte range — there is no separate "finalize" call.
- While a file has an upload in progress, `GET`/`PATCH`/plain `DELETE` on that same path are rejected with `423 Locked`, since the underlying file is already pre-allocated to its final size but not yet fully written.
- An upload session that receives no `PUT` for over an hour is treated as abandoned and purged automatically (its pre-allocated file and session are removed); to give something up sooner, cancel it explicitly via `DELETE ...?session_id=...`.
- Share codes (see [Share APIs](#share-apis)) follow the same ownership scoping as everything else here: anyone, logged in or not, can create a share code for a path under their own storage (or the shared anonymous storage, if not logged in) — there's no separate permission check, since the path itself is already namespaced to the caller.

## Battle Cat APIs

### GET /battle-cat/levels
**Description**: Filter and list Battle Cat levels by stage and up to 3 enemies. Returns an array of level collections. Internally, results may include matches for 3-enemy, 2-enemy, and 1-enemy combinations.

**Query Parameters**:
- `stage` (string, required, max length 3): Stage identifier to filter on
- `enemy` (string, required, repeated, max 3): Enemy names; pass 1 to 3 values. Only give a part of the name is not functional.
  - Examples: `?enemy=臭老兔&enemy=狗仔`
  - Wrong: `?enemy=兔` (This will return no error but you can't find the levels with an enemy named "臭老兔")

**Success Response (200)**:
Returns an array of collections. Each collection contains the requested enemies echo and a list of levels.
```json
[
  {
    "enemies": ["enemyA", "enemyB", "enemyC"],
    "levels": [
      { "level": "001", "name": "Stage 1", "hp": 1200, "enemies": "enemyA, enemyX" },
      { "level": "002", "name": "Stage 2", "hp": 1500, "enemies": "enemyB, enemyY" }
    ]
  }
]
```

**Response Schema**:
- Array of objects with:
  - `enemies` (string[]): The enemies from the query (echoed)
  - `levels` (array): Matched levels for a particular enemy combination
    - `level` (string): Level code/id
    - `name` (string): Level name
    - `hp` (number): Level HP
    - `enemies` (string): Original enemies string from DB for that level

**Error Responses**:
- `401 Unauthorized`: Invalid query parameters (binding/validation failed)
  ```json
  { "error": "Key: 'FilterLevelsRequest.Enemies' Error:Field validation for 'Enemies' failed on the 'max' tag" }
  ```

**Examples**:
```bash
# Single enemy
GET /battle-cat/levels?stage=E01&enemy=dog

# Two enemies (repeat the query parameter)
GET /battle-cat/levels?stage=E01&enemy=dog&enemy=snake

# Three enemies
GET /battle-cat/levels?stage=E01&enemy=dog&enemy=snake&enemy=boss
```

Notes:
- The endpoint may return multiple collections representing matches for three-enemy, pairwise, and single-enemy filters.

## Error Handling

All endpoints return appropriate HTTP status codes:
- `200`: Success
- `400`: Bad Request (validation errors)
- `401`: Unauthorized (authentication required or failed)
- `403`: Forbidden (insufficient permissions)
- `409`: Conflict (e.g. email already registered)
- `500`: Internal Server Error

Server errors and authentication failures return only a generic `error`; the cause is in the server log. Every response has an `X-Request-ID` header (readable by the frontend through CORS) that identifies the request in that log.

## Notes

- All passwords must be at least 8 characters long
- Email addresses must be in valid email format
- Password changes are only allowed for accounts created with email/password (not OAuth accounts)

---

## Reurl APIs

Short URL redirects. Regular users manage their own reurls; admins manage all of them.

### Reurl object

Successful responses (except delete and redirect) wrap it in `data`.

```json
{
  "ID": 1,
  "CreatedAt": "2025-11-10T10:00:00Z",
  "UpdatedAt": "2025-11-10T10:00:00Z",
  "DeletedAt": null,
  "key": "abc123",
  "target_url": "https://example.com",
  "expires_at": "2025-11-17T10:00:00Z",
  "owner_id": 1,
  "owner": {
    "ID": 1,
    "Nickname": "alice"
  }
}
```

- `ID` (uint): Reurl ID
- `CreatedAt`, `UpdatedAt` (string): RFC 3339 timestamps
- `DeletedAt` (null): Always `null` in responses
- `key` (string): Short key for redirect
- `target_url` (string): Destination URL
- `expires_at` (string, nullable): `null` means it never expires
- `owner_id` (uint): Owner user ID
- `owner` (object): `ID` and `Nickname` of the owner. Only filled by `GET /reurl` (admins) and `GET /reurl/:id`; elsewhere it is `{"ID": 0, "Nickname": ""}`, so use `owner_id`.

---

### GET /reurl
List the caller's reurls. Admins see all reurls.

**Headers**:
- `Cookie`: auth_token (required)

**Success Response (200)**: `owner` is filled for admins only.

```json
{
  "data": [
    {
      "ID": 1,
      "CreatedAt": "2025-11-10T10:00:00Z",
      "UpdatedAt": "2025-11-10T10:00:00Z",
      "DeletedAt": null,
      "key": "abc123",
      "target_url": "https://example.com",
      "expires_at": "2025-11-17T10:00:00Z",
      "owner_id": 1,
      "owner": {
        "ID": 1,
        "Nickname": "alice"
      }
    }
  ]
}
```

**Error Responses**:

| Status | `error` | When |
|---|---|---|
| 401 | `Authorization cookie is required` | No `auth_token` cookie |
| 401 | `Invalid or expired token` | Bad token |
| 500 | `db error` | Database failure |

---

### POST /reurl
Create a reurl.

**Headers**:
- `Cookie`: auth_token (required)

**Request Body**:
```json
{
  "target_url": "https://example.com",
  "expires_in": "7d",
  "key": "abc123"
}
```

- `target_url` (string, required): Destination. Absolute `http` or `https` URL with a host, at most 2048 bytes.
- `expires_in` (string, optional): `"1h"`, `"12h"`, `"1d"`, `"7d"`, `"30d"`, `"365d"`, or `""` for no expiry. Defaults to `"7d"`.
- `key` (string, optional): Public lookup key; generated if omitted or empty. 1–64 characters: letters and digits of any script, `-`, `_` (combining marks allowed after the first character).

**Success Response (201)**:

```json
{
  "data": {
    "ID": 1,
    "CreatedAt": "2025-11-10T10:00:00Z",
    "UpdatedAt": "2025-11-10T10:00:00Z",
    "DeletedAt": null,
    "key": "abc123",
    "target_url": "https://example.com",
    "expires_at": "2025-11-17T10:00:00Z",
    "owner_id": 1,
    "owner": {
      "ID": 0,
      "Nickname": ""
    }
  }
}
```

**Error Responses**:

| Status | `error` | When |
|---|---|---|
| 401 | `Authorization cookie is required` | No `auth_token` cookie |
| 401 | `Invalid or expired token` | Bad token |
| 400 | `invalid request` | Malformed body or missing `target_url`; also returns `details` |
| 400 | `invalid expires_in value` |  |
| 400 | `invalid target_url` |  |
| 400 | `invalid key` |  |
| 400 | `key already exists` |  |
| 500 | `db error` | Database failure |
| 500 | `key generation failed` |  |
| 500 | `failed to create reurl` |  |

---

### GET /reurl/:id
Get one reurl. Owner or admin only.

**Path Parameters**:
- `id` (uint, required): Reurl ID

**Headers**:
- `Cookie`: auth_token (required)

**Success Response (200)**:

```json
{
  "data": {
    "ID": 1,
    "CreatedAt": "2025-11-10T10:00:00Z",
    "UpdatedAt": "2025-11-10T10:00:00Z",
    "DeletedAt": null,
    "key": "abc123",
    "target_url": "https://example.com",
    "expires_at": "2025-11-17T10:00:00Z",
    "owner_id": 1,
    "owner": {
      "ID": 1,
      "Nickname": "alice"
    }
  }
}
```

**Error Responses**:

| Status | `error` | When |
|---|---|---|
| 401 | `Authorization cookie is required` | No `auth_token` cookie |
| 401 | `Invalid or expired token` | Bad token |
| 400 | `invalid id` | `id` is not a number |
| 403 | `not allowed` | Not the owner and not an admin |
| 404 | `not found` | No such reurl, or it has expired |
| 500 | `db error` | Database failure |

---

### PATCH /reurl/:id
Update a reurl. Owner or admin only. Omitted fields are unchanged.

**Path Parameters**:
- `id` (uint, required): Reurl ID

**Headers**:
- `Cookie`: auth_token (required)

**Request Body**:
```json
{
  "target_url": "https://new-example.com",
  "expires_in": "1d",
  "key": "new"
}
```

- `target_url` (string, optional): Absolute `http` or `https` URL with a host, at most 2048 bytes.
- `expires_in` (string, optional): Same values as `POST /reurl`, counted from now; `""` removes the expiry.
- `key` (string, optional): New public lookup key. 1–64 characters: letters and digits of any script, `-`, `_` (combining marks allowed after the first character). An empty string is rejected.

**Success Response (200)**:

```json
{
  "data": {
    "ID": 1,
    "CreatedAt": "2025-11-10T10:00:00Z",
    "UpdatedAt": "2025-11-10T10:00:00Z",
    "DeletedAt": null,
    "key": "new",
    "target_url": "https://new-example.com",
    "expires_at": "2025-11-17T10:00:00Z",
    "owner_id": 1,
    "owner": {
      "ID": 0,
      "Nickname": ""
    }
  }
}
```

**Error Responses**:

| Status | `error` | When |
|---|---|---|
| 401 | `Authorization cookie is required` | No `auth_token` cookie |
| 401 | `Invalid or expired token` | Bad token |
| 400 | `invalid id` | `id` is not a number |
| 403 | `not allowed` | Not the owner and not an admin |
| 404 | `not found` | No such reurl, or it has expired |
| 400 | `invalid request` | Malformed body; also returns `details` |
| 400 | `invalid expires_in value` |  |
| 400 | `invalid target_url` |  |
| 400 | `invalid key` |  |
| 400 | `key already exists` |  |
| 500 | `db error` | Database failure |
| 500 | `failed to update` |  |

---

### DELETE /reurl/:id
Delete a reurl. Owner or admin only.

**Path Parameters**:
- `id` (uint, required): Reurl ID

**Headers**:
- `Cookie`: auth_token (required)

**Success Response (200)**:
```json
{
  "success": true
}
```

**Error Responses**:

| Status | `error` | When |
|---|---|---|
| 401 | `Authorization cookie is required` | No `auth_token` cookie |
| 401 | `Invalid or expired token` | Bad token |
| 400 | `invalid id` | `id` is not a number |
| 403 | `not allowed` | Not the owner and not an admin |
| 404 | `not found` | No such reurl, or it has expired |
| 500 | `db error` | Database failure |
| 500 | `failed to delete` |  |

---

### GET /reurl/redirect/:key
Public redirect, no authentication.

**Path Parameters**:
- `key` (string, required): Short key

**Success Response (302)**: `Location` is the `target_url`.

**Error Responses**:

| Status | `error` | When |
|---|---|---|
| 404 | `not found` | No such key, it has expired, or its stored `target_url` is not a valid `http(s)` URL |
| 500 | `db error` | Database failure |

---

## Mail APIs

### POST /mail/webhook/resend
**Description**: Receives webhook events from Resend. It is called by Resend, not by clients. It does **not** use JWT; requests are authenticated by the Svix signature (`RESEND_WEBHOOK_SECRET`). Currently only `email.received` (an Inbound Email) is handled: a notice is sent to the recipient in `MAIL_FORWARD_TO`. Other event types are acknowledged and ignored.

**Headers (set by Resend, required)**:
- `svix-id`
- `svix-timestamp` (must be within 5 minutes of server time)
- `svix-signature`

**Request Body**: The raw Resend event, e.g.
```json
{
  "type": "email.received",
  "created_at": "2026-11-08T14:56:00.000Z",
  "data": { "email_id": "...", "from": "...", "to": ["..."], "subject": "..." }
}
```

**Success Response (200)**:
```json
{ "message": "ok" }
```
Unsupported event types return `{ "message": "ignored" }` with 200 so Resend does not retry them.

**Error Responses**:
- `400 Bad Request`: Signature valid but body is not valid JSON
- `401 Unauthorized`: Missing or invalid signature, or timestamp outside the tolerance window
- `500 Internal Server Error`: Handling the event failed, e.g. fetching or forwarding the email failed or `MAIL_FORWARD_FROM` / `MAIL_FORWARD_TO` / `RESEND_API_KEY` is wrong (Resend will retry)
- `503 Service Unavailable`: `RESEND_WEBHOOK_SECRET` is not configured (requests are never accepted unverified)

## Mail Notes

- This endpoint has no body-size or rate limit: neither the backend nor the Caddy reverse proxy enforces one.
- Forwarding: each Inbound Email produces a short notice from `MAIL_FORWARD_FROM` to `MAIL_FORWARD_TO` with the original From, To and subject, the attachment count, and an Inbox Link built from `MAIL_VIEW_URL_TEMPLATE` (`{id}` is the email id; the link is omitted when unset). The original body and attachments are never forwarded, and there is no `Reply-To`.
- Retries are safe: the forward uses the email id as Resend idempotency key, so one Inbound Email is forwarded at most once.
- Mail whose sender is `MAIL_FORWARD_FROM` is ignored to prevent forwarding loops.

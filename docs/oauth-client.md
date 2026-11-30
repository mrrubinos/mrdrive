# OAuth client for mrdrive

mrdrive talks to Google Drive with your own OAuth client. Google has no
public API to create or list this type of client, so you create it in the
Google Cloud console. One client serves all of your Google accounts.

## Create the client

1. Open https://console.cloud.google.com/projectcreate. Create a project
   with the name `mrdrive`.
2. Open https://console.cloud.google.com/apis/library/drive.googleapis.com.
   Select the `mrdrive` project and click "Enable".
3. Open https://console.cloud.google.com/auth/branding. Set the app name to
   `mrdrive`. Set the user support email and the developer contact email
   to your address. Click "Save".
4. Open https://console.cloud.google.com/auth/audience. Set the user type to
   "External".
5. On the same page, under "Test users", click "Add users". Add the address
   of each Google account that mrdrive syncs. Click "Save".
6. Open https://console.cloud.google.com/auth/clients. Click "Create client".
7. Set the application type to "Desktop app" and the name to `mrdrive`.
   Click "Create".
8. Copy the client ID and the client secret, or click "Download JSON". The
   console shows the secret only once.

The app stays in the "Testing" status. Google makes the refresh tokens of a
testing app expire after 7 days. Then the folders of the remote go to the
`needs-auth` state and do not retry. To get a new token, do these steps:

1. Run `mrdrived rclone config reconnect gdrive:`.
2. Do steps 7 to 9 of "Create the remote".
3. Run `mrdrive trigger`.

The daemon reads the new token from `rclone.conf`. A restart is not
necessary.

Do not use the client ID of another application, for example insync.

## Create the remote

Do these steps once for each Google account. Use a different remote name
for each account, for example `gdrive` and `work`.

1. Run `mrdrived rclone config`.
2. Type `n` for a new remote. Type the remote name.
3. For the storage type, type `drive`.
4. Paste the client ID and the client secret.
5. For the scope, type `1` (full access to all files).
6. Keep the defaults for the service account file and the advanced
   settings.
7. For the automatic configuration, type `y`. A browser opens.
8. In the browser, select the Google account for this remote.
9. Google warns that it did not verify the app. Continue past the warning
   and allow the access.
10. For the shared drive question, type `n`. To sync a shared drive, read
    "Shared drives" in [configuration.md](configuration.md#shared-drives).
11. Type `y` to keep the remote, then `q` to quit.

To check the remote, run `mrdrived rclone lsf gdrive:`. The command lists
the top folders of My Drive.

If Google shows "Access blocked" and says that only test users have access,
the account is not a test user. Add it as in step 5 of "Create the client".

## Publish the app

A published app ("In production") keeps its refresh tokens, so the weekly
reconnect is not necessary. The console keeps "Publish app" disabled while
the Branding page has no application home page, no privacy policy link and
no terms of service link. These links must use an authorized domain, which
you add on the same page. Without a domain of your own, keep the app in
"Testing".

Do not upload a logo. After you upload a logo, Google requires verification
of the app.

## Workspace accounts

A Workspace administrator can block unverified apps. Then step 9 shows
"Access blocked" for the work account. In that case, do one of these:

- Ask the administrator to trust the client ID of `mrdrive` in the Admin
  console, under "Security", "API controls", "App access control".
- Create a second project in the Cloud organization of the work domain. Set
  its user type to "Internal". An internal app needs no verification and no
  publishing, and its tokens do not expire after 7 days.

## Audit and clean up

| Task | Page |
| --- | --- |
| List all your projects | https://console.cloud.google.com/cloud-resource-manager |
| List the OAuth clients of a project | https://console.cloud.google.com/auth/clients |
| Delete a client | Clients page, select the client, click "Delete" |
| Shut down a project | https://console.cloud.google.com/iam-admin/settings, then "Shut down" |
| List the apps that have access to your account | https://myaccount.google.com/connections |
| Remove the access of an app | Connections page, select the app, click "Delete all connections" |

Select the project in the project picker at the top of each console page
before you read or change its clients.

A client that you delete stops working at once. Each remote that uses it
fails at the next token refresh. Before you delete a client, find the
remotes that use it with `grep client_id ~/.config/mrdrive/rclone.conf`.

A project that you shut down stays recoverable for 30 days. Its clients
stop working at once.

Google deletes an OAuth client that has no use for six months.

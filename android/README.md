# android

Kotlin app, platform views only (no AndroidX, no Play Services). Release APK is about 41 KB.
Min Android 7.0 (API 24), target API 36.

## v0.1
- First-run consent and an 18+ question. Under-18s can read chat but not post.
- Nearest stops (location stays on the phone) and stop search.
- Scheduled departures for the next 3 hours, including trips that pass midnight.
- Route view (stops and times), with a button into that route's chat.
- Route chat: one-tap chips, short text, long-press to report. Polls a CDN-cached file every 10 s, only while the chat screen is open.
- The timetable bundle is downloaded once, checked against its sha256, and refreshed only when `latest.json` changes. Works offline after the first load.

## Build

`local.properties` must point at your SDK: `sdk.dir=C:/path/to/Android/Sdk`.

```sh
./gradlew testDebugUnitTest assembleDebug          # API defaults to http://10.0.2.2:8080/ (emulator -> host)
./gradlew assembleDebug -PapiBase=http://192.168.1.5:8080/   # a phone on your Wi-Fi
./gradlew assembleRelease -PapiBase=https://your.domain/      # release must be https
```

On Windows with JDK 17, if Gradle fails with "Unable to establish loopback connection", run
`set JAVA_TOOL_OPTIONS=-Djdk.net.unixdomain.tmpdir=%USERPROFILE%\.gradle\tmp` (and create that folder) first.

## Not yet
App icon, Telugu strings (`values-te`), release signing, privacy policy link. Live tracking comes in step 3.

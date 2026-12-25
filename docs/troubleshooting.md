# Troubleshooting

| Problem | What to do |
| :--- | :--- |
| The system image is not supported | Update it in SDK Manager, or use another image from [Supported AVDs](../README.md#supported-avds). |
| GitHub cannot be reached | GitHub allows 60 requests an hour without a token; wait, or set `GITHUB_TOKEN`. |
| Setup failed | Open **Log** at the bottom of the page: the last lines show what went wrong. Running it again is safe and keeps the emulator's data. |
| "Command-line Tools" are missing | Only creating an emulator needs them. Install them in Android Studio: *SDK Manager > SDK Tools*. |
| A reboot from the manager hangs | Close the emulator and start it from avd-ksu. |
| LSPosed or Zygisk on Android 16 (API 36.1) is unstable | Give the emulator at least 4096 MB of RAM. |

## Good to know

- The SDK's system image is left alone: avd-ksu starts the emulator with its own patched copy of the
  ramdisk. **Advanced > Keep root when started from Android Studio** patches the image itself instead,
  which affects every emulator that uses it.
- For SUSFS, and for KernelSU Next on 16 KB page images, avd-ksu gives adb shell root during setup to
  install what the manager app cannot. The last restart turns it off again.
- **Reset** erases a rooted emulator's apps and data and installs the same version again.
- New emulators are created with the SDK's own `sdkmanager` and `avdmanager`. Only images that can be rooted
  are listed; a missing one is downloaded after you accept Google's license.
- After updating a system image in SDK Manager, root the emulator again: the new image can have a new kernel.

`make trackingd` builds the tracking server for Linux clusters here (amd64 and arm64, gzipped).
The app embeds these files and sends one to each cluster it launches jobs on. They aren't
committed: every build makes them from `tracking/cmd/trackingd`.

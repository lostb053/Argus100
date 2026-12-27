# JSch picks ciphers, KEX, MACs and key types by class name at runtime.
-keep class com.jcraft.jsch.** { *; }
-dontwarn org.ietf.jgss.**
-dontwarn com.sun.jna.**
-dontwarn org.bouncycastle.**
-dontwarn org.newsclub.**
-dontwarn org.slf4j.**
-dontwarn org.apache.logging.log4j.**
-dontwarn org.apache.commons.logging.**
-dontwarn org.ietf.**
-dontwarn javax.security.auth.**
-dontwarn java.util.logging.**

# Vendored termux terminal emulator (cheap to keep, avoids surprises).
-keep class com.termux.terminal.** { *; }

# Tink (inside security-crypto) references optional annotation and HTTP classes.
-dontwarn com.google.errorprone.annotations.**
-dontwarn javax.annotation.**
-dontwarn com.google.api.client.**
-dontwarn org.joda.time.**

# Config enums are persisted by name.
-keepclassmembers enum com.lostb053.argus.** { *; }

# Readable stack traces if something ever crashes.
-keepattributes SourceFile,LineNumberTable
-renamesourcefileattribute SourceFile

# WorkManager instantiates WorkDatabase_Impl via reflection (AGP 9 R8 strips <init> otherwise).
-keep class * extends androidx.room.RoomDatabase {
    void <init>();
}

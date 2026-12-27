plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

val unreleased = "0.0.0"

// Set for releases, such as 1.2.0.
val release = System.getenv("ARGUS_VERSION")?.ifBlank { null } ?: unreleased
val releaseParts = release.split(".").map { it.toInt() }

android {
    namespace = "com.lostb053.argus"
    compileSdk = 37

    defaultConfig {
        applicationId = "com.lostb053.argus"
        minSdk = 26
        targetSdk = 35
        versionCode = maxOf(1, releaseParts[0] * 10_000 + releaseParts[1] * 100 + releaseParts[2])
        versionName = release
    }

    // The privacy policy, which the agent's window shows as well.
    sourceSets["main"].assets.directories.add("../../legal")

    signingConfigs {
        create("release") {
            val ks = System.getenv("SIGNING_KEYSTORE_PATH")
            if (ks != null && file(ks).exists()) {
                storeFile = file(ks)
                storePassword = System.getenv("SIGNING_STORE_PASSWORD")
                keyAlias = System.getenv("SIGNING_KEY_ALIAS")
                keyPassword = System.getenv("SIGNING_KEY_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            val rel = signingConfigs.getByName("release")
            signingConfig = when {
                rel.storeFile != null -> rel
                // Android would refuse it as an update, and anybody can have the debug key.
                release != unreleased -> throw GradleException("Version $release needs the signing key: set SIGNING_KEYSTORE_PATH and the rest")
                else -> signingConfigs.getByName("debug")
            }
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
        isCoreLibraryDesugaringEnabled = true
    }
    buildFeatures { compose = true }
    packaging {
        resources {
            excludes += setOf("META-INF/versions/*/OSGI-INF/MANIFEST.MF", "META-INF/DEPENDENCIES", "META-INF/LICENSE*", "META-INF/NOTICE*")
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
    }
}

dependencies {
    val composeBom = platform("androidx.compose:compose-bom:2026.12.00")
    implementation(composeBom)
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-core")
    implementation("androidx.activity:activity-compose:1.13.1")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.11.1")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.11.1")
    implementation("androidx.core:core-ktx:1.20.0")
    implementation("androidx.security:security-crypto:1.1.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")
    implementation("com.squareup.okhttp3:okhttp:5.5.1")
    implementation("com.github.mwiede:jsch:2.28.10")
    // JSch needs it for ed25519 keys and hosts: Android has no EdDSA of its own.
    implementation("org.bouncycastle:bcprov-jdk18on:1.87")
    // Scans the agent's pairing code on the phone itself, without Google Play services.
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    // Dragging the dashboard's cards.
    implementation("sh.calvin.reorderable:reorderable:3.1.0")
    implementation("androidx.work:work-runtime-ktx:2.12.0")
    // Applies the startup profiles Compose and friends ship, which sideloaded installs otherwise skip.
    implementation("androidx.profileinstaller:profileinstaller:1.4.1")
    coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.1.5")
    testImplementation("junit:junit:4.13.2")
    // Real org.json on the JVM (Android's copy is a stub in unit tests).
    testImplementation("org.json:json:20261213")
}

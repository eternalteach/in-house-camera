plugins {
    id("com.android.application")
    kotlin("android")
}

android {
    namespace = "ihcam.app"
    compileSdk = 36
    defaultConfig {
        applicationId = "io.github.eternalteach.ihcam"
        minSdk = 29 // Android 10
        targetSdk = 36
        versionCode = 1
        versionName = "0.1-prototype"
        ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a", "x86_64") }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    lint { warningsAsErrors = false; abortOnError = true }
}
kotlin { compilerOptions { jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17 } }

dependencies {
    implementation("ihcam:core")
    implementation("io.github.webrtc-sdk:android:150.7871.10")
    implementation("com.google.zxing:core:3.5.3")
}

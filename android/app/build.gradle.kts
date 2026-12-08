plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

// API base URL: ./gradlew assembleDebug -PapiBase=http://192.168.1.5:8080/
// Debug defaults to the emulator's alias for the host machine.
fun apiBase(default: String) = providers.gradleProperty("apiBase").getOrElse(default)

android {
    namespace = "org.bustrack.ap"
    compileSdk = 36

    defaultConfig {
        applicationId = "org.bustrack.ap"
        minSdk = 24
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
    }

    buildTypes {
        debug {
            buildConfigField("String", "API_BASE", "\"${apiBase("http://10.0.2.2:8080/")}\"")
            manifestPlaceholders["cleartext"] = "true"
        }
        release {
            buildConfigField("String", "API_BASE", "\"${apiBase("https://example.invalid/")}\"")
            manifestPlaceholders["cleartext"] = "false"
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
        }
    }
    buildFeatures { buildConfig = true }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    testOptions { unitTests.isReturnDefaultValues = true }
}

kotlin { jvmToolchain(17) }

dependencies {
    testImplementation("junit:junit:4.13.2")
}

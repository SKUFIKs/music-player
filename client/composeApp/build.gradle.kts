import org.jetbrains.kotlin.gradle.dsl.JvmTarget

// The Android unit-test worker on Windows cannot load classes from a
// non-ASCII build path. Resolve the project directory through its 8.3 short
// alias (which still points to the same physical folder) so tests can run
// directly from paths containing Cyrillic user names.
val hostProjectPath = projectDir.absolutePath
if (System.getProperty("os.name").startsWith("Windows") && hostProjectPath.any { it.code > 127 }) {
    val shortPath = providers.exec {
        commandLine(
            "cmd",
            "/c",
            "for %I in (\"$hostProjectPath\") do @echo %~sI",
        )
    }.standardOutput.asText.get().trim()
    if (shortPath.isNotEmpty() && shortPath.all { it.code < 128 }) {
        layout.buildDirectory.set(file("$shortPath/build"))
    }
}

plugins {
    alias(libs.plugins.kotlinMultiplatform)
    alias(libs.plugins.androidApplication)
    alias(libs.plugins.composeMultiplatform)
    alias(libs.plugins.composeCompiler)
    alias(libs.plugins.kotlinSerialization)
    alias(libs.plugins.sqldelight)
}

kotlin {
    androidTarget {
        compilerOptions {
            jvmTarget.set(JvmTarget.JVM_17)
        }
    }

    sourceSets {
        val commonMain by getting {
            dependencies {
                implementation(compose.runtime)
                implementation(compose.foundation)
                implementation(compose.material3)
                implementation(compose.ui)
                implementation(compose.materialIconsExtended)

                implementation(libs.kotlinx.coroutines.core)
                implementation(libs.kotlinx.serialization.json)
                implementation(libs.kotlinx.datetime)

                implementation(libs.ktor.client.core)
                implementation(libs.ktor.client.content.negotiation)
                implementation(libs.ktor.serialization.kotlinx.json)

                implementation(libs.koin.core)
                implementation(libs.koin.compose)
                implementation(libs.androidx.lifecycle.viewmodel.compose)

                implementation(libs.sqldelight.runtime)
                implementation(libs.multiplatform.settings)

                implementation(libs.coil.compose)
                implementation(libs.coil.network.okhttp)
            }
        }

        val commonTest by getting {
            dependencies {
                implementation(kotlin("test"))
                implementation(libs.kotlinx.coroutines.test)
                implementation(libs.ktor.client.mock)
            }
        }

        val androidMain by getting {
            dependencies {
                implementation(libs.androidx.activity.compose)
                implementation(libs.koin.android)
                implementation(libs.kotlinx.coroutines.android)
                implementation(libs.ktor.client.okhttp)
                implementation(libs.okhttp)
                implementation(libs.sqldelight.android.driver)
                implementation(libs.multiplatform.settings.no.arg)

                implementation(libs.media3.exoplayer)
                implementation(libs.media3.session)
                implementation(libs.media3.datasource.okhttp)
                implementation(libs.media3.common)
            }
        }

        val androidUnitTest by getting {
            dependsOn(commonTest)
            dependencies {
                implementation(libs.junit)
                implementation(libs.kotlinx.coroutines.test)
                implementation(libs.ktor.client.mock)
                implementation(libs.sqldelight.sqlite.driver)
            }
        }
    }
}

android {
    namespace = "app.music"
    compileSdk = 35

    defaultConfig {
        applicationId = "app.music"
        minSdk = 26
        targetSdk = 35
        versionCode = 1
        versionName = "1.0"
    }

    sourceSets["main"].manifest.srcFile("src/androidMain/AndroidManifest.xml")
    sourceSets["main"].res.srcDirs("src/androidMain/res")

    buildTypes {
        getByName("debug") {
            isMinifyEnabled = false
        }
        getByName("release") {
            isMinifyEnabled = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    packaging {
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
        }
    }
}

sqldelight {
    databases {
        create("MusicDatabase") {
            packageName.set("app.music.db")
        }
    }
}

// The parts that need no Android. They build and test on any computer:
//   cd agent-android/core && ../gradlew test
pluginManagement { repositories { mavenCentral(); gradlePluginPortal() } }
dependencyResolutionManagement { repositories { mavenCentral() } }
rootProject.name = "core"

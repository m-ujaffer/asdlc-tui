package app;

import static org.junit.jupiter.api.Assertions.assertEquals;

import org.junit.jupiter.api.Test;

class VersionTest {
  @Test
  void versionIsSet() {
    assertEquals("0.1.0", Version.current());
  }
}

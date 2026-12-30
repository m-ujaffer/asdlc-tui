package app;

import java.util.Map;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

/** Health routes for the platform and the Control Tower. */
@RestController
@RequestMapping("/health")
class HealthController {
  private final boolean killSwitch;

  HealthController(@Value("${app.kill-switch}") boolean killSwitch) {
    this.killSwitch = killSwitch;
  }

  @GetMapping({"/live", "/ready"})
  Map<String, String> live() {
    return Map.of("status", "ok");
  }

  @GetMapping("/agent")
  AgentStatus agent() {
    return AgentStatus.of(killSwitch);
  }
}

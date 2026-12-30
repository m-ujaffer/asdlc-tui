package app;

import jakarta.ws.rs.GET;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.core.MediaType;
import java.util.Map;
import org.eclipse.microprofile.config.inject.ConfigProperty;

/** Health routes for the platform and the Control Tower. */
@Path("/health")
@Produces(MediaType.APPLICATION_JSON)
public class HealthResource {
  private final boolean killSwitch;

  public HealthResource(@ConfigProperty(name = "app.kill-switch") boolean killSwitch) {
    this.killSwitch = killSwitch;
  }

  @GET
  @Path("/live")
  public Map<String, String> live() {
    return Map.of("status", "ok");
  }

  @GET
  @Path("/ready")
  public Map<String, String> ready() {
    return Map.of("status", "ok");
  }

  @GET
  @Path("/agent")
  public AgentStatus agent() {
    return AgentStatus.of(killSwitch);
  }
}

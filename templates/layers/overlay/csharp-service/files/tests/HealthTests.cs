using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Mvc.Testing;
using Xunit;

namespace App.Tests;

public sealed class HealthTests(WebApplicationFactory<Program> factory) : IClassFixture<WebApplicationFactory<Program>>
{
    [Theory]
    [InlineData("/health/live", "\"status\":\"ok\"")]
    [InlineData("/health/ready", "\"status\":\"ok\"")]
    [InlineData("/health/agent", "\"component_id\"")]
    public async Task Health_routes_answer(string path, string expected)
    {
        using var client = factory.CreateClient();
        var body = await client.GetStringAsync(new Uri(path, UriKind.Relative), TestContext.Current.CancellationToken);
        Assert.Contains(expected, body, StringComparison.Ordinal);
    }

    [Fact]
    public async Task The_kill_switch_shows_in_the_status()
    {
        using var stopped = factory.WithWebHostBuilder(host => host.UseSetting("AGENT_KILL_SWITCH", "true"));
        using var client = stopped.CreateClient();
        var body = await client.GetStringAsync(
            new Uri("/health/agent", UriKind.Relative), TestContext.Current.CancellationToken);
        Assert.Contains("\"stopped\"", body, StringComparison.Ordinal);
    }
}

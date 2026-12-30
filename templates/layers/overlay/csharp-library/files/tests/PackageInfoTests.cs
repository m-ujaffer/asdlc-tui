using Xunit;

namespace App.Tests;

public class PackageInfoTests
{
    [Fact]
    public void Version_is_set() => Assert.Equal("0.1.0", PackageInfo.Version);
}

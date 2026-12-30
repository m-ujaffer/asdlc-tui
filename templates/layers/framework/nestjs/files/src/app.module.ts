import { type DynamicModule, Module } from "@nestjs/common";
import { HealthController, SETTINGS } from "./health.controller.ts";
import type { Settings } from "./settings.ts";

/** The root module. */
@Module({})
export class AppModule {}

/** Adds the settings and controllers. Import feature modules here. */
export function createModule(settings: Settings): DynamicModule {
  return {
    module: AppModule,
    controllers: [HealthController],
    providers: [{ provide: SETTINGS, useValue: settings }],
  };
}
